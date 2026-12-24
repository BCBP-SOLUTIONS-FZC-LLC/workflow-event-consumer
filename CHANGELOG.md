# Changelog

All notable changes to `workflow-events-consumer` are documented here.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

---

## [Unreleased]

### Changed

- **`platform-gincommon/v2` v2.13.0 → v2.13.1.** The release changes only the library's strict JSON binding, which this service does not use, so nothing changes for a caller. `docs/observability/metric-registry.md` names the new version; the registry is unchanged.
- **`platform-gincommon/v2` v2.12.0 → v2.13.0 and `platform-events/v2` v2.5.0 → v2.7.0.** No forward, retry or dead-letter rule changes, and no metric of this service changes. platform-events v2.6.0 aligns the help text of the shared `platform_dependency_request_seconds` with platform-gincommon's other libraries; tests now hold that start-up refuses no metric registration and that the receive watcher reads the series the SQS consumer records. `docs/observability/metric-registry.md` names the new registry version.
- **`platform-gincommon/v2` v2.10.2 → v2.12.0.** The registry adds entries for the browser SDK and approves the encryption library's three metrics; no metric of this service changes. `docs/observability/metric-registry.md` names the new registry version.

### Added

- **A queue on the Tender Service's topic** (LLD rev 1.20). `tender-gateway-q` on `tender-events`, filtered to the ten event types a browser shows, routes them to the Stream Gateway, which pushes each to the readers it names. The queue, its dead-letter queue and the IAM policy are in the example topology, the chart, `deploy/aws` and the local stack. Provision the queue and its subscription before deploying the new topology, or the consumer cannot start on the queue.
- **A queue on Notification's topic** (Notification hand-off C-WF-2). `notification-workflow-q` on `notification-events`, filtered to `NotificationCreated` and `NotificationRead`, routes both to the Stream Gateway, which pushes them to the addressed user's browser. `NotificationDeliveryFailed` is not in the filter. The queue, its dead-letter queue and the IAM policy are in the example topology, the chart, `deploy/aws/policy.json` and the local stack's `init-floci.sh`; the AsyncAPI, the runbook and the LLD list the new channel and routes. Provision the queue and its subscription before deploying the new topology, or the consumer cannot start on the queue.

### Security

- **CI runs OWASP Dependency-Check on `go.mod`** (`validate-dependencies.yml`), as the platform libraries do. A finding of CVSS 7 or above fails the pull request, `main` and the release. A suppression lives only in `config/dependency-check-suppressions.xml`, one CVE at a time, with its reason, owner and an expiry of 16 March 2027. It needs the organization secret `NVD_API_KEY`; a pull request without access to it is skipped with a notice.
- **A pull request shows only the required checks and the dependency scan.** The jobs, their names and their order are those of the IAM services' pipelines: Trivy and the smoke test run after the tests and the image build. The CHANGELOG check is a step of the quality job, the architecture lint a step of the test job, and the separate `CI gate` and `CHANGELOG updated` checks are gone. A draft or a pull request labelled `skip-ci` still skips the jobs; one that changes only documentation now runs them.

### Changed

- **`docker compose up` and the smoke test run the real Definition and Execution services** from their published images, in place of `cmd/mock-downstream`, which is removed. The images are private, so a local run needs a GHCR login with `read:packages`, and CI needs read access to both packages for this repository.
- **Go 1.27.5** builds and tests the consumer, with golangci-lint v2.16.0 and govulncheck v1.11.0.
- **`platform-gincommon` v2.8.0 → v2.10.2 and `platform-events` v2.4.0 → v2.5.0.** gincommon v2.10.2 names the JSON field in `validationErrors` whatever the order the types are built in; platform-events v2.5.0 treats SNS access and KMS errors as transient, dead-letters an event whose publish keeps timing out, and settles an outbox row only while its lease is held. The consumer publishes nothing and keeps no outbox, so no forward, retry or dead-letter rule changes.
- Go 1.27's HTTP client reads up to 256 KiB more of an answer after the consumer's own 64 KiB, so a connection is reused after a larger answer than before. The read stays bounded.
- **Documentation only; no behaviour change.** `deploy/aws/README.md` gains the steps to provision `notification-workflow-q`: dead-letter queue, queue, queue policy, filtered raw-delivery subscription, IAM, deployment order, verification and rollback.
- **Documentation only; no behaviour change** (LLD revision 1.19). The LLD records that Notification confirmed its envelope `source` as `notification-svc` and always sends one lower-case UUID `user_id`, and lists the provisioning of `notification-workflow-q` (queue, dead-letter queue, filtered subscription and queue policy limited to the `notification-events` topic ARN) as an open item for Workflow infrastructure, with Notification owning the topic and its access policy.

## [0.2.0] — 2026-12-02

A MINOR release that brings the consumer to the platform standard. Nothing an operator or a target sees changes: the forwarded request, the routing and the ack, retry and dead-letter rules are as before. LLD revision 1.18. Release it after the Stream Gateway's `0.2.0`, whose spec it copies.

### Changed (platform libraries and the targets' error format)

- **`platform-gincommon` v1.6.0 → v2.8.0** (module path `.../platform-gincommon/v2`; OpenTelemetry 1.47.0 for GO-2026-6974 and GO-2026-6975) and **`platform-events` v2.2.1 → v2.4.0**, additive; `go get -u` across the module. The registry adds `platform_unclassified_errors_total`, now in `docs/observability/metric-registry.md`.
- **The targets answer errors with the shared RFC 9457 problem.** The Execution Service, the Definition Service and the Stream Gateway moved to `platform-gincommon`'s problem body (`errorCode`, `traceId`, `validationErrors`). The consumer classifies a forward by status only and never reads the body, so no code changes; the three copies in `api/contracts/` are refreshed from those services' branches and re-pinned in `SOURCES`, and the contract tests hold every forwarded request and declared status to them.
- **A malformed contract pin fails.** A `SOURCES` line whose commit is not a commit id (for example a commit glued to its route filter) used to drop the filter silently and compare every route; `make contract-check` now fails it. The Stream Gateway line had exactly that fault and is fixed.

### Changed (checks, local stack and layout)

- **`metricslint -deny-deprecated`.** `make metrics-lint` fails on a deprecated metric name in the alerts, the docs or the runbook.
- **Platform guards.** `make platform-guards` (in `make check`, the pre-commit hook and the quality job) fails when production code imports a database driver or an SNS or SQS client, publishes or builds an envelope, keeps a ledger, builds an SQS consumer or the dead-letter publisher outside its one place, or sets up the events metrics outside `internal/observability`. The lint rules deny the same imports.
- **Floci replaces LocalStack** in compose and the integration tests (`floci/floci:2.6.0-compat`; `scripts/init-floci.sh` is the ready-hook). The flow tests and their fixture are renamed accordingly.
- **Gate scripts live in `.github/scripts`**, the IAM services' layout; `scripts/` keeps only `init-floci.sh`, which compose mounts.
- **A pre-push hook** runs the Trivy scan (`make docker-trivy`); `make install-hooks` installs it with the pre-commit hook. Skip once with `SKIP_TRIVY=1`.
- **`.claude/`** carries the shared settings, an edit-time guard hook, a gofmt hook, read-only reviewer agents and a key-files map.
- **Migration (developers).** Stop the old local stack (`docker compose down`) before `docker compose up`: the `localstack` service is now `floci`, on the same host port `4568`. `.env.example` points `AWS_ENDPOINT_URL` at `http://localhost:4568`; copy that line into a local `.env` made earlier. Run `make install-hooks` to get the new hooks.

## [0.1.0] — 2026-11-26

### Changed

- The requests forwarded to the Stream Gateway are held to its OpenAPI document: `api/contracts/stream-gateway-openapi.yaml` is copied from the gateway (listed in `api/contracts/SOURCES`, checked by `make contract-check`), and the contract tests cover all three targets, including every status the gateway declares (LLD rev 1.17).
- CI: a change under `docs/observability/` (read by the metric and alert checks) or to `docs/runbook.md` (read by the runbook, drift and alert tests) is not treated as documentation only. The PR summary learns from the gate whether a run was skipped, and reports a failed or cancelled gate as failed.
- Tests and CI: start-up is split into a run step and a serve step, each tested on every exit path (bad configuration, telemetry failure, missing topology, a full start stopped by a signal, a consumer that stops with an error, a health port that cannot be bound, a consumer that outlives the grace period). No test waits on a sleep; the metric test helper moved to `test/obstest`. The coverage profile includes `cmd/event-consumer`, and the gate is 97% overall and per package (lower floors for `cmd/event-consumer` and `internal/observability` in `COVER_PKG_FLOORS`), up from 90% overall. `make alerts-test` unit-tests every alert rule with promtool and runs in `make check` and the quality job. The image job checks that the container exits non-zero with no configuration.
- Topology file: `version` must be 1, and an unknown or misspelt key anywhere in the file fails start-up (a misspelt `routes:` used to load with no routes, so every event type went to every target). A file that still names the retired `tokenEnv` is now refused. An empty file says so, a second YAML document is refused, and the chart's topology is checked under the same rules. The PR summary counts a skipped run as passed and says it was skipped. The health server takes its listener from start-up, so a port that cannot be bound fails start-up before any consumer runs.
- Dependencies: `otelhttp` moves from v0.70.0 to v0.72.0, the release built for OpenTelemetry v1.47.0.
- Tests: the health server answers only its three routes and bounds every phase of a request; the first malformed setting is the one reported; an empty setting takes its default; registering the metrics twice keeps the first collectors.
- CI: marking a draft ready runs CI (`ready_for_review`), and adding or removing the `skip-ci` label re-runs the gate. A draft, a documentation-only change or the `skip-ci` label now all skip the same way: the Validate workflows are still called and report their checks as skipped, so no required check is left waiting (the label used to stop the Validate workflows from being called, and their checks never reported).
- Dependencies: OpenTelemetry moves from v1.46.0 to v1.47.0 (an indirect module here, through `platform-gincommon`), which fixes GO-2026-6975 (memory amplification in W3C baggage parsing) and GO-2026-6974.
- Target addresses: outside `dev` and `local`, an address with a port and no host (`http://:8080`) is refused, as is one with a path, a query, a fragment or port 0. The first sent each forward to the pod itself; the others put the events path inside the query or after the given path.
- Tests: fuzz tests for the topology loader, the target address check and the message handler (`make fuzz`; the seeds run in `make test`), and tests for a forward cancelled mid-call, an answer body beyond the 64 KiB drain limit, every transient status through the handler, joined failures of concurrent targets and the boundary values of each setting.
- Alerts: `WorkflowEventsConsumerReceiveFailing`, `WorkflowEventsConsumerQueueBacklog` and `WorkflowEventsConsumerDeadLetterBacklog` select this service's job; they read shared `platform_*` series and fired on any service's SQS failures or backlogs.
- Docs only: the in-repo LLD is brought to 1.16 (start-up, shutdown, alert and image tests, the 97% gate, and the full alert list), and the copies of the Execution and Definition internal API contracts follow those services' main branches at 59bd0db and befa50c. The routes this service calls are unchanged.
- Docs only: the in-repo LLD is brought to 1.15 (the LLM Service has no queue on the workflow event topic; the Tender Service is the one later consumer).
- Docs only: the copy of the Execution Service's internal API contract (`api/contracts/execution-internal-openapi.yaml`) follows the Execution Service's main branch at commit 67b5293. The routes this service calls are unchanged and the contract test against the copy passes.
- Contract copies: a copy in `api/contracts/` that differs from its source no longer fails `make contract-check` unless the source has a breaking change (oasdiff) on a route this service calls; the routes are a fifth column in `api/contracts/SOURCES`. The copy of the Definition Service's internal spec is refreshed from its corrected version, and the contract test treats a `405` from a target as retried, as the forwarder already does.
- CI: a change that touches only documentation (Markdown, Mermaid, `.claude/`, `docs/` except `docs/swagger/`, `LICENSE`) runs the CI gate and reports the required checks as skipped, not pending; the workflow no longer uses `paths-ignore`. The `.tools` directory is cached by the Makefile hash in the quality job, and `make test-ci` runs the unit and integration suites in parallel. No job or check name changes.
- Contract copies: `make contract-check` no longer reads a branch name from `api/contracts/SOURCES` (its branch column is gone). It compares each copy with the source repository's branch named like the branch under test when that branch exists, and with `main` otherwise; `CONTRACT_SRC_REF` overrides it. `make contract-check-test` tests the script and runs in `make check`.
- Docs only: the in-repo LLD and the copies of the Definition and Execution internal specs match the design repository (the contract copies now name the `docs/review-sync` branches). No code changed.
- Docs only: the in-repo LLD is brought to 1.14 (the ServiceAccount is always `workflow-events-consumer`) and the copy of the Execution internal spec matches the design repository. No code changed.
- Chart: `fullnameOverride: workflow-events-consumer` is the values default, so the Deployment, Service, ServiceAccount, ConfigMap and the rest are named `workflow-events-consumer` for any release name (the ServiceAccount was `<release>-workflow-events-consumer`, which the Definition, Execution and Stream Gateway policies do not list, so every forward was refused with 403). The stale values comment about merging with `.env` is removed, and `make helm-lint` runs chart tests that render the chart for several release names and walk the chart for the retired tokens. **Upgrade:** the retired chart Secret `<release>-workflow-events-consumer` carried `helm.sh/resource-policy: keep` and stays in the cluster with the retired per-target tokens; delete it by hand after upgrading (`kubectl delete secret <release>-workflow-events-consumer -n <namespace>`). The Deployment, Service and ServiceAccount are replaced under their new names.
- Chart: the pods always run as the ServiceAccount `workflow-events-consumer` (the chart's fullname), also with `serviceAccount.create: false`, where they used to run as `default`. A `serviceAccount.name` that differs is refused at render with a message naming the callers' policies, since the Definition, Execution and Stream Gateway charts admit this service by that account.
- The in-repo LLD (revision 1.12) and the contract copies of the Definition and Execution internal specs follow the design repository after the documentation audit.
- Forwarded events carry the system caller identity (`x-user-id: iam-system` and `x-tenant-roles: iam-system`) instead of a per-target `x-internal-token`: `EXECUTION_SERVICE_TOKEN`, `DEFINITION_SERVICE_TOKEN` and `WORKFLOW_STREAM_GATEWAY_TOKEN` are removed with the topology's `tokenEnv` field (an older file that still names it is read and the field ignored), the startup check for them, the chart's Secret and `secretValues`, and the compose and Makefile entries; the Definition and Execution contract copies and the LLD copy follow the design repository, and `api/contracts/SOURCES` names the services' `refactor/mesh-internal-auth` branches until they merge.
- Documentation: the LLD copy (revision 1.11) states the pause scope of the membership events in the event matrix: a department revocation causes a pause of only the instances that hold the user's task in the revoked department, and a tenant-wide revocation a pause of every instance that holds a task of the user. No code changes.
- `api/contracts/SOURCES` tracks the `main` branches of the Definition and Execution Services (it named the `feat/service` branches before the services merged).
- `platform-pgcommon/v2` moves from v2.0.0 to v2.0.2 (a patch release; an indirect module here).
- CI: the coverage step runs the new `make cover-gate`, which fails below the 90% threshold on the existing profile (it only printed the total before), and the PR summary comment shows that 90% limit with a pass or fail mark.
- The `PR summary` job posts the sticky pull request comment with the job results and the coverage figure (`.github/scripts/pr-summary.js`, as the other workflow repositories do); it only printed a line before. The test job uploads the merged coverage profile for it.
- The smoke test looks for the mock downstream's structured log line (`received event` with the event id), which the platform logger change made differ from the old `id=<id>` text; both targets are checked the same way, so a delivery to the wrong target fails it again.
- The LLD (revision 1.10) matches its own revision history in the header.
- Startup and the mock downstream log through the platform logger instead of the standard library `log`, the receive-stall readiness watch lives in `internal/observability` (the only place that imports the Prometheus client), and `make lint` forbids `database/sql`, `log`, `log/slog`, `zap`, the OpenTelemetry SDK and exporters and the Prometheus client outside `internal/observability`, plus direct pool and connection construction.
- The copy of the Execution Service's internal contract is refreshed (the `TENANT_MISMATCH` examples name the delegation, and the delegation route text no longer refers to a catch-all).

- The copy of the Definition Service's internal contract is refreshed (the example no longer carries a `role` field and the ingest route is no longer called idempotent).

- The dashboard queue carries the Execution Service's full catalog: `WorkflowTaskClaimed`, `WorkflowTaskSuperseded`, `WorkflowTaskFailed`, `WorkflowInstanceDegraded` and `WorkflowInstanceFailed` route to the Stream Gateway (sixteen types), and `WorkflowInstanceStarted` and `WorkflowInstanceForceRouted` carry an empty route. The topology, the chart, the runbook table, the AsyncAPI and the LLD agree (LLD rev 1.9).
- The AsyncAPI states each queue's redrive count of five, held by a test.
- The LocalStack init script and the integration fixture subscribe each queue with the approved `EventType` filter, so locally an event outside a queue's filter does not arrive; tests that exercise forwarding of off-filter or malformed bodies send them straight to the queue, and the smoke test publishes with the `EventType` attribute the filter matches on (LLD rev 1.8).
- Every alert carries a `runbook` annotation naming its section of `docs/runbook.md`; a test holds every link to a real section.
- The copy of Execution's internal spec is at `f53ed5d` (the `NOT_FOUND` code).
- `make docker-lint` and the CI image job run `scripts/dockerfile-credentials-check.sh`, which fails when a `RUN` that uses a build secret does not end with `trap '... rm -f ~/.git-credentials ...' EXIT`, when a `RUN` is a heredoc, or when a workflow uses a registry build cache.
- The NetworkPolicy admits Prometheus from the platform namespace `observability` (value `networkPolicy.observabilityNamespace`, formerly `monitoringNamespace: monitoring`); a test holds the value and its use.
- `platform-events/v2` is `v2.2.1`: a message whose handler dead-letter send failed stays on the queue, a failed delete after a dead-letter is retried and remembered so a redelivery is not dead-lettered twice, and the toolchain is Go 1.26.10. platform-events confirmed the handler-side dead-letter pattern, its single count by reason and the permission set (LLD rev 1.7, Appendix B item 7).
- `deploy/aws/policy-kms.json` holds the KMS statements for queues with a customer-managed key (decrypt on the source queues' key; generate-data-key and decrypt on the dead-letter queues' key, through SQS only); the IAM README, the README and the security notes no longer say the service never touches KMS, and a test requires both statements. The runbook states that a dead-letter queue can hold two copies of one message and that a redrive is safe because targets deduplicate on the envelope `id`.
- A `Smoke tests` CI job, one of the checks the organisation requires: `make smoke-test` builds the images, starts the docker-compose stack, waits for the consumer to become ready and checks that an event published to SNS reaches only the target its route names. The mock target accepts the paths the consumer forwards to (it answered only `/internal/events`).
- IAM settled both queue filters: `membership-workflow-q` delivers `MembershipRevoked` and `TenantMembershipsPurged`, and `delegation-workflow-q` delivers only `DelegationStarted` and `DelegationEnded`. The routes and AsyncAPI messages for the delegation review and escalation requests, which no longer reach the queue, are removed (LLD rev 1.6).
- The module requires Go 1.26.10: `govulncheck` reports GO-2026-6809 (`crypto/x509`) on 1.26.9; the base image digest follows.
- The receive threshold and the stall window are settings, `MAX_RECEIVE_COUNT` (default 4, at least 1) and `RECEIVE_STALL_WINDOW` (default 2m), defaults unchanged; they are in the chart values and `.env.example`. The threshold must stay below every queue's redrive count (infrastructure-owned). The docs said the retries spread over about seven minutes: a message is handled at 0, 30 s, 90 s and 210 s and dead-lettered on the fifth receive at 450 s, so a target outage of about three and a half minutes is survived (about seven and a half with a threshold of 5, after the queues' redrive count is raised). LLD rev 1.5.
- `APP_ENV` and `AWS_REGION` are required with no default, so an unset value no longer runs as `dev` in `us-east-1`; `HANDLER_TIMEOUT` and `RETRY_BACKOFF_BASE` must be positive.
- `/healthz` returns 503 until the first SQS receive has succeeded and again when none has succeeded for two minutes, so a consumer that cannot receive (denied permission, wrong queue or region) stops being ready and is restarted.
- A consumer that returns without being stopped, and a health server that cannot bind, stop the process like a failed consumer does.
- Alerts for a failing SQS receive and for a queue backlog; the dead-letter page groups by event type and reason, the labels that series carries.
- Outside `dev` and `local` every target address must be `https://`, and the forwarding client does not follow redirects, so the internal token is never sent in cleartext or to another host.
- The Dockerfile removes the private-module credential in the same `RUN` that uses it, and the release build neither reads nor exports a registry cache; the builder cache of earlier releases held the token, so the `GO_PRIVATE_TOKEN` secret needs rotating.
- `RETRY_BACKOFF_BASE` is `30s` in the code, the chart and the example environment (a test keeps them equal), so the four retries span about 7 minutes and a rolling deploy of a target no longer dead-letters the events that arrived during it. The receive threshold is exported as one constant that a test compares with the local queues' redrive count; an alert fires when any dead-letter queue is not empty, which also covers SQS moving a message itself.
- The chart sets `terminationGracePeriodSeconds` to 90s (drain 30s plus the handler deadline), enables the ServiceMonitor by default, and the alerts select the job by suffix because the ServiceMonitor's job is prefixed with the release name.
- A forward with an unknown target name fails before any target is called, so no delivered event is reported failed. A topology that routes a type to `execution` without an Execution category fails to load. The handler-duration metric labels a message `dead_lettered` or `dropped` (an empty route) instead of `ok`.
- A malformed message body is no longer written to the logs; the log keeps its size and SHA-256 and the dead-letter queue keeps the body.
- **Platform libraries** `platform-events/v2` v2.1.0 and `platform-gincommon` v1.6.0; Go 1.26.9. Collectors are built with `platform-gincommon` constructors.
- `APP_ENV` must be one of `local`, `dev`, `test`, `staging`, `prod`; a malformed number or duration fails startup instead of falling back to its default; every target's token is required outside dev and local, not only in prod; settings are cross-checked (handler timeout within the visibility timeout, forward timeout within the handler timeout).
- The chart's topology matches the example: the workflow-stream-gateway target, the dashboard queue and the 11 dashboard routes are present, and the IAM policy lists the dashboard queue.
- The health server records HTTP metrics and recovers panics through the gincommon middleware, and sets timeouts.
- Non-test code carries no comments.
- The runbook's route and category tables list every route and category by IAM's PascalCase event type, and the topology example names the queue filter policy as the source of the dropped types.
- The image builds for `TARGETARCH` (default `amd64`), carries OCI labels in the final stage and is built with `-buildvcs=false`.

### Fixed

- The LocalStack init script creates the delegation topic as `iam-delegation-events`; `iam.delegation.events` is not a valid SNS topic name, and the script stopped there before it finished.
- A production deploy could not reach its targets: addresses had to be https while the services serve plain HTTP on 8080, and egress allowed 443 only. A target address may be http naming a port outside dev, the chart points at the services on 8080 and the NetworkPolicy opens `networkPolicy.targetPorts`.
- `/healthz` followed the receive watch, so a shared SQS or STS outage restarted every pod. It is liveness now and `/readyz` carries the watch; the readiness and startup probes use `/readyz`.
- The forward client drains a bounded part of each answer, so connections are reused instead of opened for every forward.

### Added

- `workflow_events_consumer_forward_total` has a `status_class` label (`2xx`, `3xx`, `4xx`, `5xx`, `transport` for no answer, `none` for a skipped target), and a `401` or `403` from a target is logged at Error with the target, the status, the queue and the event type: the cause is a wrong caller identity or a policy denial, not a transient fault.
- A check that the documents this repository keeps in the design repository still match their copies there: `make design-sync-check` (`DESIGN_DIR` reads a local checkout, otherwise `GH_TOKEN` reads `Haroon-BCBP/design`) compares the pairs listed in `scripts/design-sync.manifest`, and `make design-sync-check-test` tests the script. CI does not run it: the design repository is a personal repository that CI does not read, so the check runs locally only.
- `TenantStateChanged` and `TenantMembershipsPurged` are routed to the Definition Service as well as to Execution: Definition records a departed tenant and purges its templates and credentials after a retention period (Definition LLD §7.4.6). The topology example, the local topology, the chart values, the runbook, the AsyncAPI and the LLD agree, and a test fails if either file routes them to one service only. The Definition contract copy and its `SOURCES` pin follow its internal spec.
- CI lints the Dockerfile, builds the image and scans it with Trivy (fixable HIGH and CRITICAL fail the build), as the other workflow services do.
- Contract tests (`test/contract`, run by `make test`) forward every event type the topology routes to the Definition Service or the Execution Service through the real forwarder and check each request, and every status the spec declares, against that service's internal OpenAPI copy in `api/contracts/`. `make contract-check` and a quality-workflow step compare each copy with its source.
- Telemetry through `platform-gincommon` and `platform-events`: the `platform_*` series (including `platform_messages_*`, `platform_dlq_*` and `platform_queue_depth`) in every scrape, `make metrics-lint`, a generated `docs/observability/metric-registry.md`, and a scrape test that also checks every metric an alert rule names exists.
- A per-message handler timeout, redelivery backoff, queue-depth metrics and malformed-body logging on every consumer (`HANDLER_TIMEOUT`, `RETRY_BACKOFF_BASE`, `RETRY_BACKOFF_MAX`, `QUEUE_DEPTH_INTERVAL`).
- A supervisor that stops the process, so the pod restarts, when any consumer exits with an error.
- The forward duration metric is recorded, and forwarded requests carry the trace context.
- Alerts for failing messages, dead-lettered messages and handler panics.
- Tests that fail when the chart's topology or `deploy/aws/policy.json` differs from `config/topology.example.yaml`.
- `make arch-lint` with a `.go-arch-lint.yml` that fixes the import direction between `internal` packages, run by `make check` and the quality workflow.
- A low-level design (`docs/lld/workflow_event_consumer.md`) with the queue and event inventory across IAM and the Workflow Engine, and `api/asyncapi.yaml`, whose channels, event types and per-event targets tests tie to the topology example.
- A queue for `delegation-workflow-q` (the `iam.delegation.events` topic) in the topology, chart, IAM policy and local stack, with explicit drops for `DelegationReviewRequested` and `DelegationEscalationRequested`.
- A permanent forward failure (`400`, `413` or `422` from every failing target) sends the original message to the queue's dead-letter queue after one delivery, through the `platform-events` DLQ publisher; transient and mixed failures keep the retry path. The IAM policy gains send and attribute-read on each `<queue>-dlq`, and a test ties it to the topology.
- The consumer forwards the original message body, so a schema-encoded event reaches its target with its payload and `dataschema` intact; it decodes nothing itself. A type outside the Execution Service's category map is not forwarded to it (it has no route for it) and is counted with result `skipped`.
- The integration tests load the topology example's routes and run the consumer with the production timeouts; config validation tests assert the error text; the chart drift test compares every target field; `buildDeps` is tested. The IRSA verification step uses a debug container because the image has no shell.
- Tests that fail when the runbook's route table or category table differs from the topology example or the category map.
- A release workflow (changelog gate, image build, Cosign signature, GitHub Release), a changelog check, `.editorconfig`, `helm-lint`, `lint-workflows`, a Dockerfile digest pin check, VERSIONING.
- Initial implementation: stateless SNS → SQS → HTTP bridge subscribing to
  `membership`, `user`, and `template` SQS queues and forwarding each event
  to `execution_service` and/or `definition_service`'s `POST /internal/events`.
- Event-type routing catalogue — each known event type routes to exactly the
  downstream service that needs it; an unrecognized type falls back to
  broadcasting to every registered target.
- `config/topology.yaml` — a single file declaring every SQS queue, every
  downstream target, and the event routing table (`internal/topology`
  package). Adding a queue, a target, or a routing rule is a config edit, not
  a Go code change. Loaded once at startup; `internal/consumer.Router` and
  `cmd/event-consumer/deps.go` are both driven entirely by it.
- `cmd/mock-downstream` — a minimal standalone binary (distinct from
  `test/mocks.Downstream`) used only by `docker compose up`, giving the
  local dev loop a fully working stack without either real downstream
  service checked out.
- `docker-compose.yml` + `scripts/init-localstack.sh` — full local dev stack
  (LocalStack + two mock downstreams + the app), auto-provisioning the same
  topology used by the integration test fixture.
- `deploy/helm` — Kubernetes Helm chart (Deployment, Service, ServiceAccount,
  ConfigMap/Secret for topology and tokens, HPA, PodDisruptionBudget,
  NetworkPolicy, ServiceMonitor). `deploy/aws` — the IAM policy for this
  service's IRSA role (SQS consume-only, never `sns:Publish`). `deploy/monitoring`
  — Prometheus alert rules.
- `.github/{CODEOWNERS,dependabot.yml,SECURITY.md,ISSUE_TEMPLATE/*}` and
  `.githooks/pre-commit` (+ `make setup`/`install-hooks`) — repo scaffolding
  parity with this org's other services.
- All-or-nothing ack semantics: a message is deleted only once every
  resolved target returns `2xx`; otherwise it stays visible for SQS's own
  redelivery and eventual DLQ move.
- Prometheus metrics (`workflow_events_consumer_forward_total`,
  `..._forward_duration_seconds`, `..._handler_duration_seconds`).
- Reusable mock downstream test double (`test/mocks.Downstream`) used by
  both unit tests and the LocalStack integration test.
- Full CI (`validate-quality`, `validate-test`), Dockerfile, and Makefile
  modeled on this org's existing service conventions.
- The defect-class linters are on (bodyclose, noctx, nilerr, gosec, contextcheck, gocritic, nolintlint, sqlclosecheck) and lint covers the `integration` build tag.

