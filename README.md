# workflow-events-consumer

The shared SNS → SQS → HTTP bridge of the BCBP Workflow Engine: it consumes a set of SQS queues and forwards each event envelope, unmodified, to the downstream service whose internal events endpoint needs it.

**Repository:** `github.com/BCBP-SOLUTIONS-FZC-LLC/workflow-events-consumer`  
**Module:** Go 1.27.5 · private module · a containerised microservice not yet deployed to any live environment

---

## Mental model

```text
SNS ──► SQS queues ──► Events Consumer ──HTTP──► Execution / Definition / Stream Gateway
                          topology.yaml: queues, targets, routing
```

| Concern | What this service owns | What it does NOT own |
| --- | --- | --- |
| **Consumption** | One SQS consumer per configured queue, started through `platform-events` | The queues, their redrive policy and dead-letter queues: infrastructure owns them |
| **Routing** | The topology file that maps each event type to its target services | What an event means: the producer owns the payload and the target owns the handling |
| **Forwarding** | One authenticated `POST` of the unmodified envelope per target, all-or-nothing per message | Idempotency: every target absorbs a redelivered envelope itself |
| **Dedup and storage** | Nothing: the service has no database and no inbox | Processed-event tables: each target keeps its own |

**Source of truth for one contract:** the topology file, [config/topology.example.yaml](config/topology.example.yaml).

---

## Why this service exists

Without a shared bridge, every service would run its own SQS consumers, retry policy and dead-letter handling. Centralising consumption gives one place that owns queue permissions, backoff, the per-message deadline and the consume metrics, and a topology file where a new queue, target or route is a configuration change rather than a code change.

---

## Contents

- [Configuration](#configuration)
- [Local development](#local-development) and [Testing](#testing)
- [Architecture](#architecture)
- [Deployment](#deployment), [Observability](#observability), [Security](#security)
- [CI](#ci), [Versioning and releases](#versioning-and-releases)
- [Out of scope](#out-of-scope) and [See also](#see-also)

> **Design** — [docs/lld/workflow_event_consumer.md](docs/lld/workflow_event_consumer.md), [api/asyncapi.yaml](api/asyncapi.yaml). **Architecture** — [ARCHITECTURE.md](ARCHITECTURE.md). **On-call** — [docs/runbook.md](docs/runbook.md). **Contributing** — [CONTRIBUTING.md](CONTRIBUTING.md).

---

## Configuration

Every queue, every downstream target, and the event-type routing table live
in **one file** — [`config/topology.example.yaml`](config/topology.example.yaml)
— loaded at startup by `internal/topology`. Adding a queue, a downstream
service, or a routing rule is a change to that file only, never to Go code.
Copy it to `config/topology.yaml`, fill in real queue URLs and target
addresses, and point `TOPOLOGY_CONFIG_PATH` at it. No secrets belong in that
file, and none are needed: every forwarded request carries `x-user-id: iam-system` and `x-tenant-roles: iam-system`, and the mesh names this service to each target.

| Env var | Purpose |
| --- | --- |
| `APP_ENV` | Required. One of `local`, `dev`, `test`, `staging`, `prod`; any other value fails startup. Outside `dev` and `local` every target address must be https, or http naming a port (the in-cluster services serve plain HTTP on 8080) |
| `HEALTH_PORT` | `/healthz`, `/readyz` and `/metrics` listen port (default `8082`) |
| `TOPOLOGY_CONFIG_PATH` | Path to the topology YAML file (default `config/topology.yaml`) |
| `AWS_REGION`, `AWS_ENDPOINT_URL` | AWS SDK region (required) and the local emulator override (Floci) |
| `CONSUMER_CONCURRENCY` | Concurrent handler goroutines per queue (default `10`) |
| `VISIBILITY_TIMEOUT` | SQS visibility timeout per queue (default `30s`) |
| `DRAIN_TIMEOUT` | Graceful-shutdown grace period per consumer (default `30s`) |
| `FORWARD_TIMEOUT` | Per-target HTTP client timeout (default `5s`) |
| `HANDLER_TIMEOUT` | Per-message deadline (default `20s`); must not exceed `VISIBILITY_TIMEOUT`, and `FORWARD_TIMEOUT` must not exceed it |
| `RETRY_BACKOFF_BASE`, `RETRY_BACKOFF_MAX` | Redelivery backoff after a failed message (defaults `30s`, `5m`); with the default receive threshold a message is handled at 0, 30 s, 90 s and 210 s and dead-lettered on its fifth receive at 450 s, so a target outage of about 3.5 minutes is survived |
| `MAX_RECEIVE_COUNT` | Receive count above which a message is dead-lettered instead of handled (default `4`, at least 1): four handling attempts, the fifth receive dead-letters. It must stay below every queue's redrive count (infrastructure-owned), or SQS moves the message first |
| `RECEIVE_STALL_WINDOW` | How long without a successful receive before `/readyz` answers 503 (default `2m`) |
| `QUEUE_DEPTH_INTERVAL` | Cadence of the queue-depth metric (default `30s`) |
| `OTEL_SERVICE_NAME`, `OTEL_EXPORTER_OTLP_ENDPOINT` | Trace and metric identity; export is off when the endpoint is unset or `none`. The NetworkPolicy allows egress on 443 and the target ports only, so a collector on another port (the usual 4317) needs an entry in `networkPolicy.additionalEgressRules` |

Each target admits this service by its identity, not by a token: the forwarded
request is the event body, unmodified, with the two identity headers (`x-user-id`, `x-tenant-roles`) and the trace
context. The topology file must say `version: 1` and hold only known keys; anything
else fails start-up.

AWS SDK credentials come from its default provider chain (IRSA / instance
role in real environments); against Floci, set
`AWS_ACCESS_KEY_ID`/`AWS_SECRET_ACCESS_KEY` to any static value — the
consumer has no static-credentials injection point of its own.

A malformed number or duration fails startup rather than falling back to a default. A queue without a redrive policy to a dead-letter queue fails startup.

## Local development

```sh
cp .env.example .env
cp config/topology.example.yaml config/topology.yaml   # fill in real queue URLs / addrs
make setup    # installs .githooks/pre-commit and pre-push
make build
make dev
```

The pre-commit hook runs tidy, format, lint, import rules and the platform guards; the pre-push hook runs the Trivy scan (`make docker-trivy`, needs `make tools`; skip once with `SKIP_TRIVY=1`).

Or run the full stack (Floci SNS and SQS `2.6.0-compat` + two mock downstreams + the app) with:

```sh
gh auth token > .go_private_token   # or any token with read access to this org's private Go modules
docker compose up
```

## Testing

```sh
make test              # unit tests, using test/mocks' mock downstreams
make test-integration  # requires Docker; SNS and SQS on the Floci emulator
make test-ci           # both suites, merged coverage over internal/ and cmd/event-consumer
make cover-gate        # 97% overall and per package (lower floors in COVER_PKG_FLOORS), on the last test-ci profile
make alerts-test       # promtool unit tests of deploy/monitoring/app-alerts.yml
make fuzz              # fuzz the topology loader, the target address check and the message handler (FUZZTIME, default 1m each); their seeds run in make test
make check             # format, lint (integration tag included), vet, import rules, the platform guards, the observability standard, the design-sync and contract-check scripts' tests, chart lint, the alert tests and the coverage gate
make contract-check    # each copy in api/contracts matches its source (the source repo's same-named branch, else main) or differs only in ways that cannot break the routes this service calls (oasdiff, routes in SOURCES); needs GH_TOKEN, or CONTRACT_SRC_DIR=<checkout> with CONTRACT_SRC_REPO=<owner/repo> for one local source
```

`make test` also runs `test/contract`: every event type the topology routes to the Definition Service, the Execution Service or the Stream Gateway is forwarded through the real forwarder and held to that service's OpenAPI copy in `api/contracts/`. The consumer reads only a target's status (`400`, `413` and `422` dead-letter; anything else is retried), never its error body, so the targets' shared RFC 9457 error format needs nothing here. A line of `api/contracts/SOURCES` whose commit is not a commit id fails `make contract-check`.

`test/mocks` provides a reusable mock downstream (`mocks.Downstream`) used by the unit and integration tests. `docker compose up` runs the real Definition and Execution services from their published images, which are private: log in to `ghcr.io` with a token that has `read:packages`. `test/obstest` reads metric values from the registry for tests in any package. No test waits on a sleep: each waits on the event it needs. CI also checks that the image exits non-zero when started without configuration.

| Command | What it does |
| --- | --- |
| `make lint` / `make arch-lint` / `make vuln` | golangci-lint, import-direction rules, dependency vulnerabilities |
| `make metrics-lint` / `make metrics-inventory` | Observability standard (`metricslint -deny-deprecated`), regenerate the inventory after every `platform-gincommon` bump |
| `make platform-guards` | Source scans: no database driver, no SNS or SQS client, nothing published, each SQS consumer and the dead-letter publisher built in one place |
| `make helm-lint` / `make lint-workflows` | Chart validation, workflow lint |
| `make design-sync-check` / `make design-sync-check-test` | Fail when a document kept here and in the design repository differs (`DESIGN_DIR=<checkout>`, or `GH_TOKEN` reads `Haroon-BCBP/design`); local only, because CI does not read the personal design repository |
| `make docker-check` / `make pin-base-images` | Dockerfile lint and scan, digest pins |

## Architecture

`cmd/event-consumer` is the composition root: configuration, telemetry, one consumer per queue, a supervisor that exits the process when a consumer stops, and the health server. `internal/topology` loads the queue, target and routing file; `internal/consumer` builds each SQS consumer and resolves an event type to targets; `internal/forwarder` is transport only. Dependency ownership: `platform-gincommon` owns logging, tracing, HTTP middleware and every metric constructor; `platform-events` owns the SQS consumer, the envelope, dead-lettering and the consume metrics. Details are in [ARCHITECTURE.md](ARCHITECTURE.md).

---

## Deployment

One image from the `Dockerfile` (target `event-consumer`), base images pinned by digest. The chart in `deploy/helm` has a Deployment, a PDB, a NetworkPolicy, an optional HPA and `ServiceMonitor`, and renders the topology into a ConfigMap. The names are fixed (`fullnameOverride: workflow-events-consumer`): the Deployment, Service and ServiceAccount are `workflow-events-consumer` whatever the release is called, because the Definition, Execution and Stream Gateway policies admit that service account, so install one release per namespace. **Upgrading from a chart that named objects after the release:** the old chart's Secret `<release>-workflow-events-consumer` carried `helm.sh/resource-policy: keep` and stays in the cluster with the retired per-target tokens; delete it by hand after the upgrade (`kubectl delete secret <release>-workflow-events-consumer -n <namespace>`), and expect the Deployment, Service and ServiceAccount to be replaced under their new names. `deploy/aws` holds the IAM policy of the service's role: SQS receive, delete, change-visibility and attribute reads on the topology's queues, and nothing else. A test fails when the chart's topology or the policy differs from `config/topology.example.yaml`. `deploy/monitoring/app-alerts.yml` holds the alert rules.

## Observability

Every series carries `domain` (`workflow`), `service` (`workflow-events-consumer`) and `environment`. Service metrics are `workflow_events_consumer_*`; the consumer, dead-letter (including the dead-letters this service sends) and queue-depth series are `platform_*` from `platform-events`. [docs/observability/metric-registry.md](docs/observability/metric-registry.md) is generated from a real scrape, and `make metrics-lint` fails on a collector built outside `internal/observability`, a name the standard rejects, an alert naming a metric that does not exist, or a stale inventory. Forwarded requests carry the trace context.

## Security

- Forwarded requests carry the system caller identity (`x-user-id` and `x-tenant-roles`, both `iam-system`) and no shared token. The headers are not a credential: mesh mutual TLS names this service, and each target's `AuthorizationPolicy` admits it. The service has no internal routes of its own, so the chart ships no `AuthorizationPolicy`.
- The IAM role can only consume SQS and send dead-letters; it never publishes and never touches S3 or Glue. With customer-managed queue keys it also needs the KMS statements in `deploy/aws/policy-kms.json`.
- The health server serves `/healthz`, `/readyz` and `/metrics` only, with read, write and idle timeouts. `/healthz` is liveness and answers while the process serves. `/readyz` answers 503 until the first SQS receive has succeeded and again when none has succeeded for `RECEIVE_STALL_WINDOW` (two minutes by default), so a consumer that cannot receive is taken out of service; the chart's liveness probe does not follow it, since a restart cannot fix an SQS or STS outage.
- Container: distroless, non-root, read-only root filesystem, all capabilities dropped.

---

## CI

Pull requests and pushes run `ci.yml`: draft pull requests and those labelled `skip-ci` skip every job. It runs `validate-quality`, `validate-test` and `validate-dependencies` (the OWASP Dependency-Check scan of `go.mod`, failing at CVSS 7; suppressions only in `config/dependency-check-suppressions.xml`), and an image job that lints the Dockerfile, builds the image and scans it with Trivy for fixable HIGH and CRITICAL findings, and a smoke test (`make smoke-test`) that starts the docker-compose stack, waits for the consumer to become ready and checks that the real Definition Service accepts an event published to SNS and the Execution Service, which its route does not name, never receives it. `validate-quality` requires a CHANGELOG entry on pull requests that touch code or configuration.

## Versioning and releases

Releases are Git tags `vMAJOR.MINOR.PATCH` cut on the merged commit after the CHANGELOG `[Unreleased]` section moves to a versioned heading. The `Release` workflow refuses a tag with no CHANGELOG entry, builds, scans and signs the image, and creates the GitHub Release. See [VERSIONING.md](VERSIONING.md) and [CHANGELOG.md](CHANGELOG.md).

---

## Out of scope

| Concern | Owner |
| --- | --- |
| Queues, topics, subscriptions and redrive policies | Infrastructure |
| Event payload schemas | The producing services |
| Processing and deduplicating an event | Each target service |

This repository carries no `LICENSE` file: it is private and proprietary to BCBP Solutions.

## See also

- [LLD](docs/lld/workflow_event_consumer.md) · [AsyncAPI](api/asyncapi.yaml) · [ARCHITECTURE.md](ARCHITECTURE.md) · [CONTRIBUTING.md](CONTRIBUTING.md) · [VERSIONING.md](VERSIONING.md) · [CHANGELOG.md](CHANGELOG.md) · [docs/runbook.md](docs/runbook.md)
