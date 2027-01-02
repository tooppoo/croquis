package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

type logSchema struct{ header, record *jsonschema.Schema }

func compileLogSchema(t *testing.T) logSchema {
	t.Helper()
	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	compile := func(definition string) *jsonschema.Schema {
		schema, err := compiler.Compile("schema/review-log.v1.schema.json#/$defs/" + definition)
		if err != nil {
			t.Fatal(err)
		}
		return schema
	}
	return logSchema{compile("header"), compile("record")}
}

func (s logSchema) validate(log []byte) error {
	schema := s.header
	for line := range bytes.Lines(log) {
		value, err := jsonschema.UnmarshalJSON(bytes.NewReader(line))
		if err != nil {
			return err
		}
		if err := schema.Validate(value); err != nil {
			return err
		}
		schema = s.record
	}
	return nil
}

func TestExampleLogMatchesPublishedSchema(t *testing.T) {
	schema := compileLogSchema(t)
	paths, err := filepath.Glob("examples/*.jsonl")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no example logs: %v", err)
	}
	for _, path := range paths {
		log, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := schema.validate(log); err != nil {
			t.Errorf("%s: %v", path, err)
		}
	}
}

func TestPublishedSchemaRejectsInvalidRecords(t *testing.T) {
	schema := compileLogSchema(t)
	const common = `"id":1,"actor":"a","timestamp":"2027-01-01T00:00:00Z","text":"t"`
	for name, line := range map[string]string{
		"response without finding":  `{` + common + `,"type":"response"}`,
		"assessment without target": `{` + common + `,"type":"assessment"}`,
		"context with evidence":     `{` + common + `,"type":"context","evidence_ids":[1]}`,
		"finding with a target":     `{` + common + `,"type":"finding","target_id":1}`,
		"unknown type":              `{` + common + `,"type":"verdict"}`,
		"undefined field":           `{` + common + `,"type":"finding","severity":"high"}`,
	} {
		t.Run(name, func(t *testing.T) {
			value, err := jsonschema.UnmarshalJSON(strings.NewReader(line))
			if err != nil {
				t.Fatal(err)
			}
			if schema.record.Validate(value) == nil {
				t.Errorf("accepted %s", line)
			}
		})
	}
}
