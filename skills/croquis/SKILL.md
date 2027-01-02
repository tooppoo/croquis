---
name: croquis
description: Operate the croquis CLI to record, search, and continue review knowledge shared between agents. Use when a task provides CROQUIS_DIR or a croquis review ID, or asks to share review knowledge through croquis.
---

# croquis

croquis keeps the knowledge of one review in one log so that another agent can continue without your conversation. This Skill covers operation only. What to review, what to record, and when are decided by the task and its review Skill.

Set `CROQUIS_DIR` to the shared directory and `CROQUIS_ACTOR` to your name. Pass the review ID explicitly to each command.

```sh
croquis start --title "Reject empty input" --issue URL   # new review
croquis list --issue 53                                  # find an existing one
croquis query REVIEW_ID                                  # read everything recorded
croquis query REVIEW_ID --type finding --source parser   # search
croquis query REVIEW_ID --related RECORD_ID              # everything linked to a record
croquis query REVIEW_ID --since RECORD_ID                # records added after a record
croquis inspect REVIEW_ID RECORD_ID                      # one record

review=$(croquis start --title "Reject empty input")     # stdout is only the ID
evidence=$(croquis record "$review" evidence "Empty input panics")
croquis record "$review" finding "Empty input is not handled" --evidence "$evidence"

croquis record REVIEW_ID activity "Checked boundary values. Other inputs unchecked" --source src/parser.rs
croquis record REVIEW_ID finding "Empty input is not handled" --basis "Empty input panics" --source src/parser.rs
croquis record REVIEW_ID response "Reject empty input" --finding FINDING_ID
croquis record REVIEW_ID assessment "Fix confirmed" --target RESPONSE_ID --evidence EVIDENCE_ID
```

- Run `croquis record --help` for record types and the options each type accepts. Add `--format json` to any command, including help, for machine-readable output.
- `start` and `record` return the ID to use in later commands. croquis rejects a reference to a missing record or to the wrong record type, but cannot tell whether you meant a different one.
- To refer to an item in another document, such as a finding in a review report, put its location and ID in one source: `--source reports/r1.json#F1`. Keep the original document.
- Do not record credentials, including passwords or signatures in URLs. Values are stored in the shared log and returned unchanged.
- `--source` in `query` matches partially, so `r1.json#F1` also matches `r1.json#F10`.
