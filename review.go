package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"uuid"
)

const schemaVersion = 1

type RecordType string

const (
	Context    RecordType = "context"
	Activity   RecordType = "activity"
	Evidence   RecordType = "evidence"
	Finding    RecordType = "finding"
	Response   RecordType = "response"
	Assessment RecordType = "assessment"
)

var recordTypes = []RecordType{Context, Activity, Evidence, Finding, Response, Assessment}

type Reference string

var urlCredentials = regexp.MustCompile(`(://)[^/?#\s]*@`)

func (r *Reference) UnmarshalText(text []byte) error {
	*r = Reference(urlCredentials.ReplaceAll(text, []byte("$1")))
	return nil
}

type Header struct {
	Type          string    `json:"type"`
	SchemaVersion int       `json:"schema_version"`
	ID            uuid.UUID `json:"id"`
	Title         string    `json:"title"`
	Issue         Reference `json:"issue,omitempty"`
	PR            Reference `json:"pr,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

type Record struct {
	ID          int         `json:"id"`
	Type        RecordType  `json:"type"`
	Actor       string      `json:"actor"`
	Timestamp   time.Time   `json:"timestamp"`
	Text        string      `json:"text"`
	Sources     []Reference `json:"sources,omitempty"`
	Skills      []string    `json:"skills,omitempty"`
	Tools       []string    `json:"tools,omitempty"`
	EvidenceIDs []int       `json:"evidence_ids,omitempty"`
	FindingID   int         `json:"finding_id,omitempty"`
	TargetID    int         `json:"target_id,omitempty"`
}

func (r Record) references() []int {
	refs := append([]int{}, r.EvidenceIDs...)
	for _, id := range []int{r.FindingID, r.TargetID} {
		if id != 0 {
			refs = append(refs, id)
		}
	}
	return refs
}

type Store struct{ dir string }

func (s Store) path(id uuid.UUID) string {
	return filepath.Join(s.dir, id.String()+".jsonl")
}

func (s Store) create(h Header) (changed bool, err error) {
	return s.write(h.ID, os.O_CREATE|os.O_EXCL, h)
}

func (s Store) append(id uuid.UUID, records []Record) (changed bool, err error) {
	lines := make([]any, len(records))
	for i, r := range records {
		lines[i] = r
	}
	return s.write(id, os.O_APPEND, lines...)
}

func (s Store) write(id uuid.UUID, mode int, lines ...any) (changed bool, err error) {
	var buf bytes.Buffer
	for _, line := range lines {
		if err := encodeJSON(&buf, line); err != nil {
			return false, err
		}
	}
	f, err := os.OpenFile(s.path(id), os.O_WRONLY|mode, 0o644)
	if err != nil {
		return false, err
	}
	written, err := f.Write(buf.Bytes())
	err = errors.Join(err, f.Close())
	changed = written > 0 || mode&os.O_CREATE != 0
	if err != nil && changed {
		err = &Failure{
			Code: "WRITE_INCOMPLETE", Category: categoryFilesystem,
			Message:  fmt.Sprintf("The review log was changed but may be incomplete: %v.", err),
			Recovery: "Free space or fix the file system, remove the incomplete last line (or the file if it has no complete line), then run the command again.",
			Path:     s.path(id),
		}
	}
	return changed, err
}

func (s Store) headers() ([]Header, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	headers := []Header{}
	for _, e := range entries {
		name, isLog := strings.CutSuffix(e.Name(), ".jsonl")
		id, err := uuid.Parse(name)
		if !isLog || err != nil {
			continue
		}
		var h Header
		if err := s.scan(id, func(d *json.Decoder) error { return d.Decode(&h) }); err != nil {
			return nil, err
		}
		headers = append(headers, h)
	}
	return headers, nil
}

func (s Store) records(id uuid.UUID) ([]Record, error) {
	records := []Record{}
	err := s.scan(id, func(d *json.Decoder) error {
		var header json.RawMessage
		if err := d.Decode(&header); err != nil {
			return err
		}
		for {
			var r Record
			if err := d.Decode(&r); errors.Is(err, io.EOF) {
				return nil
			} else if err != nil {
				return err
			}
			records = append(records, r)
		}
	})
	return records, err
}

func (s Store) scan(id uuid.UUID, read func(*json.Decoder) error) error {
	f, err := os.Open(s.path(id))
	if errors.Is(err, fs.ErrNotExist) {
		return &Failure{
			Code: "REVIEW_NOT_FOUND", Category: categoryInput,
			Message:  fmt.Sprintf("Review %s does not exist.", id),
			Recovery: "Run `croquis list` to find the review ID, or check CROQUIS_DIR.",
			Path:     s.path(id),
		}
	} else if err != nil {
		return err
	}
	defer f.Close()
	if err := read(json.NewDecoder(f)); err != nil {
		return &Failure{
			Code: "LOG_UNREADABLE", Category: categoryInput,
			Message: fmt.Sprintf("The review log could not be decoded: %v.", err),
			Path:    s.path(id),
		}
	}
	return nil
}

func encodeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}
