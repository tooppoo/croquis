# croquis

A CLI that lets multiple agents record, search, and reuse review knowledge for one task. It handles IDs, timestamps, and storage. It does not start agents, order their work, or define a review policy.

Logs live as long as the task. Each review is a single file in a directory you choose, so sharing, archiving, and discarding a log are ordinary file operations.

## Use

```sh
mise install
mise run build

export CROQUIS_DIR=/path/to/existing/shared/directory
bin/croquis --help
```

Help is the command reference. Add `--format json` to get it in machine-readable form.

- [skills/croquis](skills/croquis/SKILL.md) teaches an agent how to operate the CLI.
- [schema/review-log.v1.schema.json](schema/review-log.v1.schema.json) is the data contract for external processing, with an [example log](examples/550e8400-e29b-41d4-a716-446655440000.jsonl). The schema and the command names are provisional.
- [e2e/scenarios.repor](e2e/scenarios.repor) contains executable usage scenarios, and [e2e/review-request.repor](e2e/review-request.repor) shows how to keep a review report traceable.

## Constraints

- Commands on the same review must run one at a time. Concurrent writes are not coordinated.
- ID references are not checked against existing records.

## Verify

```sh
mise run test
```
