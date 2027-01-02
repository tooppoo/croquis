package main

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/alecthomas/kong"
)

type CLI struct {
	Format  string           `help:"Output format." enum:"text,json" default:"text"`
	Version kong.VersionFlag `help:"Print the version."`

	Start   StartCmd   `cmd:"" help:"Create a review log and return its review ID. Text output writes only the ID to stdout."`
	List    ListCmd    `cmd:"" help:"Find reviews by header. Filters are combined with AND."`
	Record  RecordCmd  `cmd:"" help:"Append one knowledge record to a review and return its record ID. Text output writes only the ID to stdout. Put -- before the arguments if TEXT starts with a dash."`
	Query   QueryCmd   `cmd:"" help:"Return the records of a review in ID order. Filters are combined with AND."`
	Inspect InspectCmd `cmd:"" help:"Return one record."`
}

type command interface {
	execute(Store) (Outcome, error)
	resultType() reflect.Type
}

type Outcome struct {
	Result      any
	FileChanges []FileChange
}

type Mutation struct {
	DryRun bool `help:"Report the planned file change without writing."`
}

func (m Mutation) isDryRun() bool { return m.DryRun }

func (m Mutation) apply(action, path string, write func() (changed bool, err error)) ([]FileChange, error) {
	if m.DryRun {
		return []FileChange{{Action: action, Path: path, State: "planned"}}, nil
	}
	changed, err := write()
	if !changed {
		return nil, err
	}
	return []FileChange{{Action: action, Path: path, State: "completed"}}, err
}

type StartCmd struct {
	Title string `required:"" help:"Task title."`
	Issue string `help:"Related issue URL. Stored as is, never fetched." placeholder:"URL"`
	PR    string `name:"pr" help:"Related pull request URL. Stored as is, never fetched." placeholder:"URL"`
	Mutation
}

type StartResult struct {
	ID uuid.UUID `json:"id"`
}

func (StartCmd) resultType() reflect.Type { return reflect.TypeFor[StartResult]() }

func (c StartCmd) execute(s Store) (Outcome, error) {
	h := Header{
		Type: "header", SchemaVersion: schemaVersion, ID: uuid.NewV7(),
		Title: c.Title, Issue: c.Issue, PR: c.PR, CreatedAt: now(),
	}
	changes, err := c.apply("create", s.path(h.ID), func() (bool, error) { return s.create(h) })
	return Outcome{StartResult{h.ID}, changes}, err
}

type ListCmd struct {
	Title string `help:"Keep titles containing this text."`
	Issue string `help:"Keep reviews with this issue URL or number. A number matches every repository." placeholder:"NUMBER_OR_URL"`
	PR    string `name:"pr" help:"Keep reviews with this pull request URL or number. A number matches every repository." placeholder:"NUMBER_OR_URL"`
}

func (ListCmd) resultType() reflect.Type { return reflect.TypeFor[[]Header]() }

func (c ListCmd) execute(s Store) (Outcome, error) {
	headers, err := s.headers()
	headers = slices.DeleteFunc(headers, func(h Header) bool {
		return !strings.Contains(h.Title, c.Title) || !matchesReference(h.Issue, c.Issue) || !matchesReference(h.PR, c.PR)
	})
	return Outcome{Result: headers}, err
}

type RecordCmd struct {
	ReviewID uuid.UUID  `arg:"" help:"Review ID returned by start or list."`
	Type     RecordType `arg:"" enum:"${record_types}" help:"context: requirements, background, intent, constraints. activity: what was examined, cleared, or left unchecked. evidence: observations and verification results. finding: a problem, proposal, or evaluation. response: a fix, rebuttal, or deferral of a finding. assessment: a re-evaluation of a finding or response."`
	Text     string     `arg:"" help:"Body of the record."`

	Actor    string   `required:"" env:"CROQUIS_ACTOR" help:"Name of the recorder."`
	Source   []string `sep:"none" help:"Referenced file, URL, or artifact."`
	Skill    []string `sep:"none" help:"Skill or review policy used."`
	Tool     []string `sep:"none" help:"Tool used."`
	Evidence []int    `sep:"none" help:"ID of a supporting evidence record." placeholder:"ID" applies_to:"finding,response,assessment"`
	Finding  int      `help:"ID of the finding being answered." placeholder:"ID" applies_to:"response" required_for:"response"`
	Target   int      `help:"ID of the finding or response being assessed." placeholder:"ID" applies_to:"assessment" required_for:"assessment"`
	Basis    string   `help:"Also create an evidence record with this text and link the finding to it. It shares source, skill, and tool." applies_to:"finding"`
	Mutation
}

type RecordResult struct {
	ID                 int        `json:"id"`
	Type               RecordType `json:"type"`
	CreatedEvidenceIDs []int      `json:"created_evidence_ids,omitempty"`
}

func (RecordCmd) resultType() reflect.Type { return reflect.TypeFor[RecordResult]() }

func (c RecordCmd) AfterApply(ctx *kong.Context) error {
	for _, flag := range ctx.Selected().Flags {
		appliesTo, requiredFor := typesIn(flag, "applies_to"), typesIn(flag, "required_for")
		given := !flag.Target.IsZero()
		if given && appliesTo != nil && !slices.Contains(appliesTo, string(c.Type)) {
			return fmt.Errorf("--%s applies only to: %s", flag.Name, strings.Join(appliesTo, ", "))
		}
		if !given && slices.Contains(requiredFor, string(c.Type)) {
			return fmt.Errorf("--%s is required for %s", flag.Name, c.Type)
		}
	}
	return nil
}

func decodeRecordID(ctx *kong.DecodeContext, target reflect.Value) error {
	var text string
	if err := ctx.Scan.PopValueInto("record ID", &text); err != nil {
		return err
	}
	id, err := strconv.Atoi(strings.TrimPrefix(text, "#"))
	if err != nil {
		return fmt.Errorf("expected a record ID such as 36, but got %q", text)
	}
	target.SetInt(int64(id))
	return nil
}

func typesIn(flag *kong.Flag, tag string) []string {
	if !flag.Tag.Has(tag) {
		return nil
	}
	return strings.Split(flag.Tag.Get(tag), ",")
}

func (c RecordCmd) execute(s Store) (Outcome, error) {
	existing, err := s.records(c.ReviewID)
	if err != nil {
		return Outcome{}, err
	}
	if err := c.checkReferences(existing, s.path(c.ReviewID)); err != nil {
		return Outcome{}, err
	}
	nextID := 1
	if len(existing) > 0 {
		nextID = existing[len(existing)-1].ID + 1
	}
	record := Record{
		ID: nextID, Type: c.Type, Actor: c.Actor, Timestamp: now(), Text: c.Text,
		Sources: c.Source, Skills: c.Skill, Tools: c.Tool,
		EvidenceIDs: c.Evidence, FindingID: c.Finding, TargetID: c.Target,
	}
	added := []Record{record}
	result := RecordResult{ID: record.ID, Type: record.Type}
	if c.Basis != "" {
		evidence := record
		evidence.Type, evidence.Text, evidence.EvidenceIDs = Evidence, c.Basis, nil
		record.ID++
		record.EvidenceIDs = append(slices.Clone(c.Evidence), evidence.ID)
		added = []Record{evidence, record}
		result = RecordResult{ID: record.ID, Type: record.Type, CreatedEvidenceIDs: []int{evidence.ID}}
	}
	changes, err := c.apply("modify", s.path(c.ReviewID), func() (bool, error) { return s.append(c.ReviewID, added) })
	return Outcome{result, changes}, err
}

func (c RecordCmd) checkReferences(existing []Record, path string) error {
	types := map[int]RecordType{}
	for _, r := range existing {
		types[r.ID] = r.Type
	}
	check := func(option string, id int, accepted ...RecordType) error {
		actual, exists := types[id]
		if slices.Contains(accepted, actual) {
			return nil
		}
		problem := "does not exist"
		if exists {
			problem = fmt.Sprintf("is %s, not %s", actual, joinTypes(accepted, " or "))
		}
		return &Failure{
			Code: "REFERENCE_INVALID", Category: categoryInput,
			Message:  fmt.Sprintf("Record %d given to %s %s.", id, option, problem),
			Recovery: "Run `croquis query` with the review ID to find the intended record ID.",
			Path:     path,
		}
	}
	for _, id := range c.Evidence {
		if err := check("--evidence", id, Evidence); err != nil {
			return err
		}
	}
	if c.Finding != 0 {
		if err := check("--finding", c.Finding, Finding); err != nil {
			return err
		}
	}
	if c.Target != 0 {
		return check("--target", c.Target, Finding, Response)
	}
	return nil
}

type QueryCmd struct {
	ReviewID uuid.UUID `arg:"" help:"Review ID returned by start or list."`

	Type    RecordType `enum:",${record_types}" default:"" help:"Keep this record type."`
	Source  string     `help:"Keep records with a source containing this text."`
	Skill   string     `help:"Keep records with exactly this skill."`
	Tool    string     `help:"Keep records with exactly this tool."`
	Actor   string     `help:"Keep records by exactly this actor."`
	Text    string     `help:"Keep records whose body contains this text."`
	Since   int        `help:"Keep records after this ID." placeholder:"ID"`
	Related int        `help:"Keep this record and every record connected to it through ID references in either direction. Applied before the other filters." placeholder:"ID"`
}

func (QueryCmd) resultType() reflect.Type { return reflect.TypeFor[[]Record]() }

func (c QueryCmd) execute(s Store) (Outcome, error) {
	records, err := s.records(c.ReviewID)
	return Outcome{Result: c.filter(records)}, err
}

type InspectCmd struct {
	ReviewID uuid.UUID `arg:"" help:"Review ID returned by start or list."`
	RecordID int       `arg:"" help:"Record ID."`
}

func (InspectCmd) resultType() reflect.Type { return reflect.TypeFor[Record]() }

func (c InspectCmd) execute(s Store) (Outcome, error) {
	records, err := s.records(c.ReviewID)
	if err != nil {
		return Outcome{}, err
	}
	i := slices.IndexFunc(records, func(r Record) bool { return r.ID == c.RecordID })
	if i < 0 {
		return Outcome{}, &Failure{
			Code: "RECORD_NOT_FOUND", Category: categoryInput,
			Message:  fmt.Sprintf("Record %d does not exist in review %s.", c.RecordID, c.ReviewID),
			Recovery: "Run `croquis query` with the review ID to see its record IDs.",
			Path:     s.path(c.ReviewID),
		}
	}
	return Outcome{Result: records[i]}, nil
}

func now() time.Time { return time.Now().UTC().Truncate(time.Second) }
