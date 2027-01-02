package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

type fataler interface {
	Helper()
	Fatalf(string, ...any)
}

func call[T any](t fataler, dir string, args ...string) T {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if code := run(append([]string{"--format=json"}, args...), dir, &stdout, &stderr); code != 0 {
		t.Fatalf("croquis %q exited %d: %s", args, code, stderr.String())
	}
	var envelope struct{ Result T }
	if err := json.Unmarshal(stdout.Bytes(), &envelope); err != nil {
		t.Fatalf("croquis %q: %v", args, err)
	}
	return envelope.Result
}

type modelRecord struct {
	id                     int
	kind, actor, text      string
	sources, skills, tools []string
	evidence               []int
	finding, target        int
}

func (m modelRecord) refs() []int {
	return slices.DeleteFunc(append(slices.Clone(m.evidence), m.finding, m.target), func(id int) bool { return id == 0 })
}

func (m modelRecord) args(review string) []string {
	args := []string{"record", "--actor=" + m.actor}
	for option, values := range map[string][]string{"source": m.sources, "skill": m.skills, "tool": m.tools} {
		for _, v := range values {
			args = append(args, "--"+option+"="+v)
		}
	}
	for _, id := range m.evidence {
		args = append(args, "--evidence="+strconv.Itoa(id))
	}
	if m.finding != 0 {
		args = append(args, "--finding="+strconv.Itoa(m.finding))
	}
	if m.target != 0 {
		args = append(args, "--target="+strconv.Itoa(m.target))
	}
	return append(args, "--", review, m.kind, m.text)
}

func (m modelRecord) matches(r Record) bool {
	return r.ID == m.id && string(r.Type) == m.kind && r.Actor == m.actor && r.Text == m.text &&
		slices.EqualFunc(r.Sources, m.sources, func(r Reference, s string) bool { return string(r) == s }) && slices.Equal(r.Skills, m.skills) && slices.Equal(r.Tools, m.tools) &&
		slices.Equal(r.EvidenceIDs, m.evidence) && r.FindingID == m.finding && r.TargetID == m.target
}

func recordIDs(records []Record) []int {
	var ids []int
	for _, r := range records {
		ids = append(ids, r.ID)
	}
	return ids
}

func idsOf(model []modelRecord, kinds ...string) []int {
	var ids []int
	for _, m := range model {
		if slices.Contains(kinds, m.kind) {
			ids = append(ids, m.id)
		}
	}
	return ids
}

var (
	words   = rapid.SampledFrom([]string{"a", "ab", "b", "src/a.go", "src/b.go", "x,y"})
	wordSet = rapid.SliceOfN(words, 0, 2)
)

func drawRecord(t *rapid.T, model []modelRecord) modelRecord {
	kinds := []string{"context", "activity", "evidence", "finding"}
	findings, targets, evidence := idsOf(model, "finding"), idsOf(model, "finding", "response"), idsOf(model, "evidence")
	if len(findings) > 0 {
		kinds = append(kinds, "response", "assessment")
	}
	m := modelRecord{
		id: len(model) + 1, kind: rapid.SampledFrom(kinds).Draw(t, "kind"), actor: words.Draw(t, "actor"),
		text:    rapid.OneOf(words, rapid.String()).Draw(t, "text"),
		sources: wordSet.Draw(t, "sources"), skills: wordSet.Draw(t, "skills"), tools: wordSet.Draw(t, "tools"),
	}
	switch m.kind {
	case "response":
		m.finding = rapid.SampledFrom(findings).Draw(t, "finding")
	case "assessment":
		m.target = rapid.SampledFrom(targets).Draw(t, "target")
	}
	if len(evidence) > 0 && slices.Contains([]string{"finding", "response", "assessment"}, m.kind) {
		m.evidence = rapid.SliceOfNDistinct(rapid.SampledFrom(evidence), 0, 2, rapid.ID).Draw(t, "evidence")
	}
	return m
}

func connected(model []modelRecord, origin int) []int {
	size := len(model) + 1
	reach := make([][]bool, size)
	for i := range reach {
		reach[i] = make([]bool, size)
		reach[i][i] = true
	}
	for _, m := range model {
		for _, ref := range m.refs() {
			reach[m.id][ref], reach[ref][m.id] = true, true
		}
	}
	for via := range size {
		for from := range size {
			for to := range size {
				reach[from][to] = reach[from][to] || reach[from][via] && reach[via][to]
			}
		}
	}
	var ids []int
	for id := 1; id < size; id++ {
		if reach[origin][id] {
			ids = append(ids, id)
		}
	}
	return ids
}

func TestRecordedKnowledgeIsPreservedAndSearchable(t *testing.T) {
	schema := compileLogSchema(t)
	root := t.TempDir()
	rapid.Check(t, func(t *rapid.T) {
		dir, err := os.MkdirTemp(root, "")
		if err != nil {
			t.Fatal(err)
		}
		review := call[struct{ ID string }](t, dir, "start", "--title=property").ID
		logPath := filepath.Join(dir, review+".jsonl")
		readLog := func() []byte {
			log, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal(err)
			}
			return log
		}

		var model []modelRecord
		for range rapid.IntRange(1, 12).Draw(t, "count") {
			m := drawRecord(t, model)
			before := readLog()
			if got := call[RecordResult](t, dir, m.args(review)...); got.ID != m.id || string(got.Type) != m.kind {
				t.Fatalf("recorded %+v, want %+v", got, m)
			}
			if !bytes.HasPrefix(readLog(), before) {
				t.Fatalf("recording changed earlier lines")
			}
			model = append(model, m)
		}
		if err := schema.validate(readLog()); err != nil {
			t.Fatalf("log violates the published schema: %v", err)
		}
		if got := call[[]Record](t, dir, "query", review); !slices.EqualFunc(model, got, modelRecord.matches) {
			t.Fatalf("query returned %+v, want %+v", got, model)
		}

		probe := rapid.SampledFrom(model).Draw(t, "probe")
		if got := call[Record](t, dir, "inspect", review, strconv.Itoa(probe.id)); !probe.matches(got) {
			t.Fatalf("inspect returned %+v, want %+v", got, probe)
		}

		for _, origin := range model {
			got := recordIDs(call[[]Record](t, dir, "query", review, "--related="+strconv.Itoa(origin.id)))
			if want := connected(model, origin.id); !slices.Equal(got, want) {
				t.Fatalf("records related to %d are %v, want %v", origin.id, got, want)
			}
		}

		filters := []struct {
			arg  string
			keep func(modelRecord) bool
		}{
			{"--type=" + probe.kind, func(m modelRecord) bool { return m.kind == probe.kind }},
			{"--actor=" + probe.actor, func(m modelRecord) bool { return m.actor == probe.actor }},
			{"--text=a", func(m modelRecord) bool { return strings.Contains(m.text, "a") }},
			{"--source=src/", func(m modelRecord) bool {
				return slices.ContainsFunc(m.sources, func(s string) bool { return strings.Contains(s, "src/") })
			}},
			{"--skill=a", func(m modelRecord) bool { return slices.Contains(m.skills, "a") }},
			{"--tool=a", func(m modelRecord) bool { return slices.Contains(m.tools, "a") }},
			{"--since=" + strconv.Itoa(probe.id), func(m modelRecord) bool { return m.id > probe.id }},
			{"--related=" + strconv.Itoa(probe.id), func(m modelRecord) bool {
				return slices.Contains(connected(model, probe.id), m.id)
			}},
		}
		args, want := []string{"query", review}, []int(nil)
		chosen := rapid.SliceOfNDistinct(rapid.IntRange(0, len(filters)-1), 1, 3, rapid.ID).Draw(t, "filters")
		for _, i := range chosen {
			args = append(args, filters[i].arg)
		}
		for _, m := range model {
			if !slices.ContainsFunc(chosen, func(i int) bool { return !filters[i].keep(m) }) {
				want = append(want, m.id)
			}
		}
		if got := recordIDs(call[[]Record](t, dir, args...)); !slices.Equal(got, want) {
			t.Fatalf("croquis %q returned %v, want %v", args, got, want)
		}
	})
}
