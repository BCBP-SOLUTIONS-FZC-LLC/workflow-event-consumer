# Key Files to Know

Critical implementation files for `workflow-events-consumer`. See [ARCHITECTURE.md](../ARCHITECTURE.md) for the layer model, flows and package map.

- **`cmd/event-consumer/main.go`**, **`deps.go`**, **`supervise.go`**, **`health.go`** — the composition root: configuration, telemetry before any collector, the topology, the dead-letter publisher, one consumer per queue under a supervisor that stops the process when one exits with an error, and the health server with the receive-stall readiness check.
- **`cmd/mock-downstream/`** — the compose-only stand-in for a target service.
- **`internal/topology/`** — loads and validates the topology file (`load.go`, `config.go`) and resolves each event type to its targets (`resolve.go`).
- **`internal/consumer/queue.go`** — the one place an SQS consumer is built, with its retry, visibility and dead-letter options. **`handler.go`** — forwards the original envelope body. **`routing.go`** — event type to targets.
- **`internal/forwarder/`** — the HTTP forward to each target (`target.go`), the outcome classification by status (`category.go`), fan-out over targets (`forwarder.go`).
- **`internal/observability/`** — the `workflow_events_consumer_*` collectors (`metrics.go`), `InitTelemetry` (`telemetry.go`), the receive watch behind readiness (`receive_watch.go`).
- **`internal/config/config.go`** — every environment variable, its default and its validation.
- **`config/topology.example.yaml`**, **`config/topology.local.yaml`** — the topology template and the compose one; **`deploy/aws/policy.json`** — the IAM policy the queues need.
- **`api/asyncapi.yaml`**, **`api/contracts/`** — the consumed events and the copies of the targets' internal specs, pinned in `api/contracts/SOURCES` and checked by `make contract-check`.
- **`deploy/helm/`**, **`deploy/monitoring/app-alerts.yml`** — the chart and the alert rules with their promtool tests.
- **`scripts/init-floci.sh`** — the Floci ready-hook compose mounts; **`.github/scripts/`** — the gate scripts, including the `make platform-guards` scans. **`.claude/hooks/guard-invariants.sh`** blocks the same violations at edit time.
- **`test/integration/`** — the flows against Floci SNS and SQS; **`test/contract/`** — forwarded requests held to the targets' specs.
