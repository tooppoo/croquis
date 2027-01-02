package main

import (
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
)

func (q QueryCmd) filter(records []Record) []Record {
	var reachable map[int]bool
	if q.Related != 0 {
		reachable = related(records, q.Related)
	}
	matched := []Record{}
	for _, r := range records {
		if (reachable == nil || reachable[r.ID]) &&
			r.ID > q.Since &&
			(q.Type == "" || r.Type == q.Type) &&
			(q.Actor == "" || r.Actor == q.Actor) &&
			(q.Skill == "" || slices.Contains(r.Skills, q.Skill)) &&
			(q.Tool == "" || slices.Contains(r.Tools, q.Tool)) &&
			(q.Source == "" || slices.ContainsFunc(r.Sources, func(s Reference) bool { return strings.Contains(string(s), string(q.Source)) })) &&
			strings.Contains(r.Text, q.Text) {
			matched = append(matched, r)
		}
	}
	return matched
}

func related(records []Record, origin int) map[int]bool {
	neighbours := map[int][]int{}
	for _, r := range records {
		for _, ref := range r.references() {
			neighbours[r.ID] = append(neighbours[r.ID], ref)
			neighbours[ref] = append(neighbours[ref], r.ID)
		}
	}
	reachable := map[int]bool{origin: true}
	for pending := []int{origin}; len(pending) > 0; pending = pending[1:] {
		for _, id := range neighbours[pending[0]] {
			if !reachable[id] {
				reachable[id] = true
				pending = append(pending, id)
			}
		}
	}
	return reachable
}

func matchesReference(stored, wanted Reference) bool {
	if wanted == "" || stored == wanted {
		return true
	}
	if _, err := strconv.ParseUint(string(wanted), 10, 64); err != nil {
		return false
	}
	u, err := url.Parse(string(stored))
	return err == nil && path.Base(u.Path) == string(wanted)
}
