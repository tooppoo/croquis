package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"time"
)

type Category string

const (
	categoryInternal    Category = "internal"
	categoryUsage       Category = "usage"
	categoryInput       Category = "input"
	categoryFilesystem  Category = "filesystem"
	categoryEnvironment Category = "environment"
)

var exitCodes = map[Category]int{
	categoryInternal:    1,
	categoryUsage:       2,
	categoryInput:       3,
	categoryFilesystem:  4,
	categoryEnvironment: 5,
}

type Failure struct {
	Code     string
	Category Category
	Message  string
	Recovery string
	Path     string
}

func (f *Failure) Error() string { return f.Message }

func classify(err error) *Failure {
	var failure *Failure
	if errors.As(err, &failure) {
		return failure
	}
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return &Failure{
			Code: "FILE_ACCESS_FAILED", Category: categoryFilesystem,
			Message:  err.Error(),
			Recovery: "Check that CROQUIS_DIR names an existing directory you can read and write.",
			Path:     pathErr.Path,
		}
	}
	return &Failure{Code: "INTERNAL_ERROR", Category: categoryInternal, Message: err.Error()}
}

type FileChange struct {
	Action string `json:"action"`
	Path   string `json:"path"`
	State  string `json:"state"`
}

type Envelope struct {
	SchemaVersion string       `json:"schemaVersion"`
	Status        string       `json:"status"`
	Command       string       `json:"command"`
	ExitCode      int          `json:"exitCode"`
	DryRun        bool         `json:"dryRun"`
	Result        any          `json:"result,omitempty"`
	Error         *ErrorReport `json:"error,omitempty"`
	FileChanges   []FileChange `json:"fileChanges"`
	Warnings      []struct{}   `json:"warnings"`
	Logs          []struct{}   `json:"logs"`
}

type ErrorReport struct {
	Code        string   `json:"code"`
	Category    Category `json:"category"`
	Message     string   `json:"message"`
	Recoverable bool     `json:"recoverable"`
	Recovery    string   `json:"recovery,omitempty"`
	Causes      []Cause  `json:"causes"`
}

type Cause struct {
	Message string `json:"message"`
	Path    string `json:"path"`
}

type Report struct {
	Command string
	DryRun  bool
	Outcome Outcome
	Failure *Failure
}

func (r Report) exitCode() int {
	if r.Failure == nil {
		return 0
	}
	return exitCodes[r.Failure.Category]
}

func (r Report) render(format string, stdout, stderr io.Writer) error {
	w := stdout
	if r.Failure != nil {
		w = stderr
	}
	if format == "json" {
		return encodeJSON(w, r.envelope())
	}
	_, err := io.WriteString(w, r.text())
	return err
}

func (r Report) envelope() Envelope {
	e := Envelope{
		SchemaVersion: "1", Status: "success", Command: r.Command, ExitCode: r.exitCode(), DryRun: r.DryRun,
		Result: r.Outcome.Result, FileChanges: r.Outcome.FileChanges,
		Warnings: []struct{}{}, Logs: []struct{}{},
	}
	if e.FileChanges == nil {
		e.FileChanges = []FileChange{}
	}
	if f := r.Failure; f != nil {
		e.Status, e.Result = "error", nil
		e.Error = &ErrorReport{
			Code: f.Code, Category: f.Category, Message: f.Message,
			Recoverable: f.Recovery != "", Recovery: f.Recovery, Causes: []Cause{},
		}
		if f.Path != "" {
			e.Error.Causes = []Cause{{f.Message, f.Path}}
		}
	}
	return e
}

func (r Report) text() string {
	var b strings.Builder
	if f := r.Failure; f != nil {
		fmt.Fprintf(&b, "error[%s]: %s\n", f.Code, f.Message)
		if f.Path != "" {
			fmt.Fprintf(&b, "  file: %s\n", f.Path)
		}
		if f.Recovery != "" {
			fmt.Fprintf(&b, "  recovery: %s\n", f.Recovery)
		}
		writeFileChanges(&b, r.Outcome.FileChanges)
		return b.String()
	}
	switch result := r.Outcome.Result.(type) {
	case StartResult:
		fmt.Fprintf(&b, "review %s\n", result.ID)
	case RecordResult:
		fmt.Fprintf(&b, "%s #%d\n", result.Type, result.ID)
		for _, id := range result.CreatedEvidenceIDs {
			fmt.Fprintf(&b, "%s #%d\n", Evidence, id)
		}
	case []Header:
		for _, h := range result {
			fmt.Fprintf(&b, "%s  %s\n", h.ID, h.Title)
			writeList(&b, "issue", h.Issue)
			writeList(&b, "pr", h.PR)
		}
	case []Record:
		for _, record := range result {
			writeRecord(&b, record)
		}
	case Record:
		writeRecord(&b, result)
	}
	writeFileChanges(&b, r.Outcome.FileChanges)
	return b.String()
}

func writeFileChanges(b *strings.Builder, changes []FileChange) {
	for _, c := range changes {
		fmt.Fprintf(b, "%s: %s %s\n", c.State, c.Action, c.Path)
	}
}

func writeRecord(b *strings.Builder, r Record) {
	fmt.Fprintf(b, "#%d %s by %s at %s\n", r.ID, r.Type, r.Actor, r.Timestamp.Format(time.RFC3339))
	fmt.Fprintf(b, "  %s\n", strings.ReplaceAll(r.Text, "\n", "\n  "))
	writeList(b, "sources", r.Sources...)
	writeList(b, "skills", r.Skills...)
	writeList(b, "tools", r.Tools...)
	for _, ref := range []struct {
		label string
		ids   []int
	}{{"evidence", r.EvidenceIDs}, {"finding", []int{r.FindingID}}, {"target", []int{r.TargetID}}} {
		for _, id := range ref.ids {
			if id != 0 {
				fmt.Fprintf(b, "  %s: #%d\n", ref.label, id)
			}
		}
	}
}

func writeList[T ~string](b *strings.Builder, label string, values ...T) {
	var joined []string
	for _, v := range values {
		if v != "" {
			joined = append(joined, string(v))
		}
	}
	if len(joined) > 0 {
		fmt.Fprintf(b, "  %s: %s\n", label, strings.Join(joined, ", "))
	}
}
