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
croquis query REVIEW_ID --related 4                      # everything linked to record 4
croquis query REVIEW_ID --since 7                        # records added after record 7
croquis inspect REVIEW_ID 4                              # one record

croquis record REVIEW_ID activity "Checked boundary values. Other inputs unchecked" --source src/parser.rs
croquis record REVIEW_ID finding "Empty input is not handled" --basis "Empty input panics" --source src/parser.rs
croquis record REVIEW_ID response "Reject empty input" --finding 4
croquis record REVIEW_ID assessment "Fix confirmed" --target 5 --evidence 6
```

- Run `croquis record --help` for record types and the options each type accepts. Add `--format json` to any command, including help, for machine-readable output.
- Check IDs with `query` before you reference them. croquis does not verify that a referenced record exists.
- To refer to an item in another document, such as a finding in a review report, put its location and ID in one source: `--source reports/r1.json#F1`. Keep the original document.
- `--source` in `query` matches partially, so `r1.json#F1` also matches `r1.json#F10`.
