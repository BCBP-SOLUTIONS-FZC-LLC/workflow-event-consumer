# CLAUDE.md

## What This Repo Is

`workflow-events-consumer` is a Go service that consumes SQS queues and forwards each event envelope, unmodified, to the downstream services named by a topology file. It has no database and no inbox; each target deduplicates for itself.

## Getting Started

Run `make help` for the targets, or see [README.md](../README.md). Use `make test`, `make lint`, `make check` rather than calling the tools directly.

## Critical Rules

- **Logs, metrics and traces go through `platform-gincommon` only; every SQS consume, dead-letter and event envelope through `platform-events` only.** Collectors are built in `internal/observability` as `workflow_events_consumer_*`; `make metrics-lint` enforces it (with `-deny-deprecated`), and `make metrics-inventory` follows every `platform-gincommon` bump. `observability.InitTelemetry` runs before any collector is created. The service has no database and publishes nothing; `make platform-guards` and the `.claude` guard hook hold that.
- The consumer classifies a target's answer by status only and never reads an error body. The copies of the targets' internal specs in `api/contracts` are pinned in `SOURCES` and checked against the same-named branch by `make contract-check`; refresh them when a target's spec changes.
- A gap in a platform library is written up for Platform in `Notes/cross-team` (outside this repo), never built here. Gate scripts live in `.github/scripts`; `scripts/` holds only what compose mounts. The key files are listed in [key-files.md](key-files.md).
- A consumer that exits with an error stops the process, so the pod restarts; never log and continue.
- The topology example, the chart's `topology` values, `deploy/aws/policy.json`, `api/asyncapi.yaml` and the runbook's tables change together; a test fails when they differ. The LLD and the AsyncAPI have a copy in the design repo, kept identical.
- `make arch-lint` fixes the import direction between `internal` packages; a new package gets a component in `.go-arch-lint.yml`.
- Never add a `replace` directive to `go.mod`, and never import from a local path.
- Non-test code carries no comments except `//go:` and `//nolint`.
- Update the README, ARCHITECTURE, the runbook and the CHANGELOG with the change; do not bloat this file with code specifics.
