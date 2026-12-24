# Workflow Events Consumer — Low-Level Design

> **In-repo copy.** This file is this repo's own copy of this document, kept content-identical to the design repo's published copy. The two are intentionally allowed to differ only on embed-vs-link mechanics — never on content.

## Workflow Engine Platform — Inbound Event Bridge

| Field | Value |
| --- | --- |
| Document Type | Low-Level Design (LLD) |
| Service | Workflow Events Consumer (`workflow-events-consumer`, repository `workflow-event-consumer`) |
| Subsystem | Workflow Engine — inbound event delivery |
| Version | 1.22 |
| Date | 2026-12-24 |
| Status | Approved |
| Audience | Workflow Engine team, IAM, platform/infra |
| Owner database | None (stateless) |

### Revision history

| Version | Date | Notes |
| --- | --- | --- |
| 1.0 | 2026-10-12 | Initial LLD. Specifies the queue and event inventory across IAM and the Workflow Engine, the forwarding and failure semantics, the topology file, configuration, observability, deployment permissions and the test strategy, with the open items against IAM and the other Workflow documents in Appendix B. |
| 1.1 | 2026-10-12 | Production-readiness review. The health endpoint fails after two minutes without a successful receive (§4 item 8); `APP_ENV` and `AWS_REGION` are required (§6); target addresses are https outside `dev` and `local` and redirects are not followed (§4 item 2); the default backoff base is 30 seconds and the retry window about seven minutes (§4 item 6, §6); the handler metric labels dead-lettered and dropped messages (§7); the chart sets the termination grace period, enables the ServiceMonitor and selects alerts by job suffix (§8); the image build leaves no credential in a layer or cache (§8); malformed message bodies stay out of the logs (§7). Appendix A decisions 10 to 14 and Appendix B are updated, and Appendix B item 4 is resolved by the corrections to the Workflow HLD §9.1, the Execution LLD rev 1.76 and the Execution AsyncAPI. |
| 1.2 | 2026-10-13 | Contract tests against the targets' specs (§9, register item 9). Every event type routed to the Definition Service or the Execution Service is forwarded through the real forwarder and checked against that service's internal OpenAPI copy in `api/contracts/`, with its source recorded in `SOURCES` and checked by `make contract-check`; every declared status must be classified as permanent or retried. |
| 1.3 | 2026-10-14 | **In-cluster targets over HTTP, liveness apart from readiness, and the answers the consumer reads** (§4 items 2, 5 and 8, register item 12). A target address is https, or http naming a port, outside `dev` and `local`; the chart points at the services' plain HTTP port 8080 and the NetworkPolicy opens it. `/healthz` is liveness and `/readyz` follows the receive watch. A `502 EVENT_DECODE_FAILED` from a target is a transient failure like any 5xx: retried, then dead-lettered by the receive count. The SNS subscriptions into the queues must use raw message delivery, as `platform-events` requires. The forward client drains a bounded part of each answer so connections are reused. |
| 1.4 | 2026-10-18 | **The tenant offboarding events also reach the Definition Service** (§3, §5). `TenantStateChanged` and `TenantMembershipsPurged` were routed to Execution alone, so a departed tenant's templates and credentials stayed. Both are routed to the Definition Service as well, which records the tenant for a purge after a retention period (Definition LLD §7.4.4, §7.4.6); the category path rule stays Execution-only, so Definition receives them on its single events path. |
| 1.5 | 2026-10-19 | **The receive threshold and the stall window are settings, and the retry span is stated as it is** (§4 items 6 and 8). The threshold was a constant and the stall window a constant, so a different downstream outage budget needed a code change; they are `MAX_RECEIVE_COUNT` (default 4) and `RECEIVE_STALL_WINDOW` (default two minutes), defaults unchanged. The text said the retries spread over about seven minutes and covered a rolling deploy; with the library dead-lettering a message whose receive count exceeds the threshold, a message is handled four times, the last at 210 seconds, and dead-lettered on the fifth receive at 450 seconds, so the outage survived is about three and a half minutes (seven and a half with a threshold of 5, which needs the queues' redrive count raised first). |
| 1.6 | 2026-10-22 | **IAM's queue filters are settled** (§2, §3.2, Appendix B). Organisation and Membership adds `MembershipRevoked` and `TenantMembershipsPurged` to `membership-workflow-q`'s filter (its LLD rev 2.34), and the Delegation Service approved `delegation-workflow-q` filtered to `DelegationStarted` and `DelegationEnded` (its LLD rev 2.23). The delegation review and escalation requests no longer reach the queue, so their routes are removed. |
| 1.7 | 2026-10-22 | **platform-events confirmed the dead-letter pattern** (§8, Appendix B). The handler-side dead-letter, its single count by reason, the threshold rule and the permission set are as built; Appendix B item 7 is resolved. The consumer moves to platform-events v2.2.1. The permission paragraph adds decrypt on the source queues' key for customer-managed encryption, and states that an SNS-fed queue cannot use the AWS-managed SQS key. |
| 1.8 | 2026-10-27 | **The local stack filters as production does, and every alert names its runbook section** (§3.1, §3.2, §8). The LocalStack subscriptions carried no filter, so locally every event on a topic arrived; they now use the approved `EventType` filters. `MembershipRevoked` and `TenantMembershipsPurged` are inside the membership queue's filter (rev 1.6), which two rows still contradicted. Definition marks a returned tenant on any other `TenantStateChanged` status. Each alert carries a `runbook` annotation naming its section of the runbook. |
| 1.9 | 2026-11-01 | **The dashboard queue carries the Execution Service's full catalog** (§3.1, §3.2, §3.4). The queue's filter and the routes listed eleven of the 18 event types. `WorkflowTaskClaimed`, `WorkflowTaskSuperseded`, `WorkflowTaskFailed`, `WorkflowInstanceDegraded` and `WorkflowInstanceFailed` now route to the Stream Gateway, which makes sixteen; `WorkflowInstanceStarted` and `WorkflowInstanceForceRouted` carry an empty route. The Execution Service adds `started_by_user_id` to the degraded and failed events so the gateway can route them. |
| 1.10 | 2026-11-03 | **The header matches the revision history** (header). The header still said version 1.5 of 2026-10-19 after rows 1.6 to 1.9. The receive-stall readiness watch now lives in the observability package, the only place that imports the Prometheus client, and `make lint` forbids the platform-library bypasses; behaviour is unchanged. |
| 1.11 | 2026-11-11 | **The membership events name the pause scope** (§3.2). A department revocation causes a pause only of the instances that hold the user's task in the revoked department; a tenant-wide revocation causes a pause of every instance that holds a task of the user. |
| 1.12 | 2026-11-11 | **The consumer forwards with the system caller identity and no per-target token** (§4; §5; §6; Appendix A). Each forwarded request carries `x-user-id` and `x-tenant-roles` set to `iam-system`, and the targets admit it by mesh identity. The target token variables no longer exist. |
| 1.13 | 2026-11-11 | **The forward counter carries a status class, a refused identity is logged at Error and the chart names are fixed** (§4; §7; §8). `workflow_events_consumer_forward_total` has a `status_class` label (`2xx`, `3xx`, `4xx`, `5xx`, `transport`, `none`). A `401` or `403` from a target is logged at Error with the queue, the target, the status and the event type. The chart sets `fullnameOverride: workflow-events-consumer`, so the ServiceAccount matches the callers' authorization policies whatever the release is called. |
| 1.14 | 2026-11-11 | **The ServiceAccount is always `workflow-events-consumer`** (§8). The pods run as the chart's fixed name in every case, so the authorization policies of the Definition Service, the Execution Service and the Stream Gateway admit them. A different `serviceAccount.name` fails the render. |
| 1.15 | 2026-11-22 | **The LLM Service has no queue on the workflow event topic** (§1; §3.4; Appendix B). The Execution Service's events reach the audit, notification, Tender and dashboard consumers only, and the Tender Service is the one later consumer that joins. |
| 1.16 | 2026-11-24 | **Start-up, shutdown, alerts and the image are tested, and the coverage gate is 97 percent per package** (§4 item 2; §5; §7; §9; Appendix B). Every start-up failure exits non-zero, a signal or a stopped consumer drains the same way, and a consumer that outlives the grace period does not hold back the telemetry flush. No test orders events by a sleep. Every alert rule has a test, and the alerts also cover forward errors, slow handling and a failed scrape. The image exits non-zero without configuration. The topology file must state version 1 and carry no unknown key. Fuzz tests hold the topology loader, the target address rule and the message handler to their rules, and a target address names a host and carries no path, query or fragment. The gate holds each package to 97 percent, with lower floors only for the process entry point and process-wide telemetry set-up. |
| 1.17 | 2026-11-25 | **The requests forwarded to the Stream Gateway are held to its contract** (§9; Appendix B item 9). The Stream Gateway publishes an OpenAPI document for its events endpoint, so the contract tests hold the requests forwarded to all three targets, and the statuses each declares, to its document. Appendix B item 9 is resolved, and the earlier closed item numbered 9 is item 10. |
| 1.18 | 2026-12-02 | **The platform standard** (§7, §9). The consumer moves to `platform-gincommon` v2.8.0 and `platform-events` v2.4.0. The three targets answer every error with the platform's shared RFC 9457 problem; the consumer reads only the status, so delivery, retries and dead-lettering are unchanged, and the copies of the three targets' specs are refreshed. A contract pin whose commit is not a commit id fails the check instead of dropping its route filter. The metric linter also fails on a deprecated name. Source scans keep the service off any database and keep each SQS consumer and the dead-letter publisher in one place. The local stack and the integration tests move from LocalStack to the Floci emulator. |
| 1.19 | 2026-12-05 | **Notification's queue is documented and its provisioning is an open item** (§2, §3.1, §3.2, Appendix B item 11; Notification hand-off C-WF-2). `notification-workflow-q` on `notification-events` carries `NotificationCreated` and `NotificationRead` to the Stream Gateway. Notification confirmed the envelope `source` is `notification-svc` and that both events always carry one lower-case UUID `user_id`, and takes the topic and its access policy; the queue, its dead-letter queue, the filtered subscription and the queue policy are Workflow's. |
| 1.20 | 2026-12-17 | **The Tender Service's browser events are relayed** (§1, §2, §3.1, §3.2, Appendix B items 6 and 12). `tender-gateway-q` on `tender-events` carries ten event types to the Stream Gateway, which pushes each to the readers it names. Provisioning the queue and its subscription is an open item. |
| 1.21 | 2026-12-23 | **The current platform libraries.** The consumer runs `platform-gincommon` v2.13.0 and `platform-events` v2.7.0. Forwarding, retries, dead-lettering, metrics and configuration are unchanged. |
| 1.22 | 2026-12-24 | **The current platform library.** The consumer runs `platform-gincommon` v2.13.1. The release changes only the strict reading of request bodies, which the consumer does not use. Forwarding, retries, dead-lettering, metrics and configuration are unchanged. |

---

## Table of Contents

1. [Overview and Scope](#1-overview-and-scope)
2. [Architecture](#2-architecture)
3. [Event Inventory](#3-event-inventory)
4. [Forwarding and Failure Semantics](#4-forwarding-and-failure-semantics)
5. [Topology File](#5-topology-file)
6. [Configuration](#6-configuration)
7. [Observability](#7-observability)
8. [Deployment and Permissions](#8-deployment-and-permissions)
9. [Testing Strategy](#9-testing-strategy)
- [Appendix A: Design Decisions](#appendix-a-design-decisions)
- [Appendix B: Open Items](#appendix-b-open-items)

---

## 1. Overview and Scope

The Workflow Events Consumer receives SQS messages from the queues the Workflow Engine owns and forwards each message, unmodified, over HTTP to the Workflow services that act on it. The Definition Service, the Execution Service and the Stream Gateway each expose one internal events endpoint and hold no queue subscription of their own.

The consumer has no database and no inbox. Each target deduplicates redelivered events itself. It publishes no events and keeps no outbox.

The inventory covers the events IAM publishes that a Workflow service acts on, the Execution Service's lifecycle events that the Stream Gateway and the Execution Service consume, and the events of Notification and of the Tender Service that the Stream Gateway pushes to a browser. The Tender Service reads its own inbound queues; this consumer forwards nothing to it.

---

## 2. Architecture

```mermaid
flowchart LR
    IAM["IAM topics<br/>membership, user, delegation"] --> Q1[("membership-workflow-q<br/>user-wf-q<br/>delegation-workflow-q")]
    EX["Execution Service<br/>wf-workflow-events"] --> Q2[("wf-workflow-dash-q")]
    NO["Notification<br/>notification-events"] --> Q3[("notification-workflow-q")]
    TE["Tender Service<br/>tender-events"] --> Q4[("tender-gateway-q")]
    Q1 --> C["Workflow Events Consumer"]
    Q2 --> C
    Q3 --> C
    Q4 --> C
    C -->|HTTP| DEF["Definition Service"]
    C -->|HTTP| EXE["Execution Service"]
    C -->|HTTP| SG["Stream Gateway"]
    C -.->|permanent failure| DLQ[("queue DLQ")]
```

One consumer runs per queue declared in the topology file, each with its own concurrency, visibility timeout and per-message deadline. All consumers share one forwarder. A consumer that stops with an error, a consumer that returns without being stopped, and a health server that cannot bind stop the process, and the pod restarts.

Logs, metrics and traces go through `platform-gincommon`. Every queue receive, dead-letter send and envelope goes through `platform-events`.

---

## 3. Event Inventory

### 3.1 Queues

| Queue | Topic | Owner of the queue | Subscription filter |
| --- | --- | --- | --- |
| `membership-workflow-q` | `iam-membership-events` | Workflow | `TenderAssigneeOverridden`, `DepartmentMembershipGranted`, `DepartmentMembershipRevoked`, `DepartmentMembershipLevelChanged`, `TenantStateChanged`, `MembershipRevoked`, `TenantMembershipsPurged` (IAM Organisation and Membership AsyncAPI) |
| `user-wf-q` | `iam-user-events` | Workflow | `UserAvailabilityChanged`, `UserDeleted` (IAM User Profile AsyncAPI) |
| `delegation-workflow-q` | `iam.delegation.events` | Workflow | `DelegationStarted`, `DelegationEnded` (IAM Delegation LLD rev 2.23: the subscription filter, with raw message delivery) |
| `wf-workflow-dash-q` | `wf-workflow-events` | Workflow | The sixteen types of §3.2 that the Stream Gateway renders (Stream Gateway LLD §3.2) |
| `notification-workflow-q` | `notification-events` | Workflow | `NotificationCreated`, `NotificationRead` (Notification HLD §6.2). `NotificationDeliveryFailed` is not delivered. |
| `tender-gateway-q` | `tender-events` | Workflow | `TenderDocumentIndexed`, `TenderDocumentQuarantined`, `TenderKeyInformationExtracted`, `TenderKeyInformationReExtracted`, `TenderSectionSubmitted`, `TenderSectionReviewed`, `TenderSectionReturned`, `TenderSectionSourceRemoved`, `TenderSubmissionIssued`, `TenderSubmissionResponseReceived` (Tender Service AsyncAPI, the messages whose `x-queues` name this queue) |

Every queue has a dead-letter queue named `<queue>-dlq` and a redrive count of 5. The local stack and the integration tests subscribe each queue with the same filter on the `EventType` message attribute, so locally an event outside a queue's filter does not arrive either.

### 3.2 Event matrix

An event type absent from the topology's routes is sent to every target that accepts it; the Execution Service accepts only the types in §3.3. Every type below has an explicit route, so the fallback is a safety net for new types.

| Event type | Topic | Queue | Targets | Behaviour |
| --- | --- | --- | --- | --- |
| `TenantStateChanged` | `iam-membership-events` | `membership-workflow-q` | execution, definition | The resolved tenant lifecycle relay. Execution pauses, resumes or terminates the tenant's instances; for a status of offboarded Definition records the tenant for the purge of its templates and credentials, and any other status marks a recorded tenant as returned. |
| `DepartmentMembershipRevoked` | `iam-membership-events` | `membership-workflow-q` | definition | A department membership removal. Definition invalidates the draft and published versions the user is a default assignee on in that department and asks Execution to pause only the instances that hold the user's task in that department. |
| `MembershipRevoked` | `iam-membership-events` | `membership-workflow-q` | definition, execution | A user removed from a tenant. Definition invalidates every draft and published version the user is a default assignee on and asks Execution to pause every instance that holds a task of the user; Execution also vacates the user's active assignments. |
| `TenantMembershipsPurged` | `iam-membership-events` | `membership-workflow-q` | execution, definition | The tenant offboarding cascade signal. Execution terminates the tenant's non-terminal instances and Definition records the tenant for the purge of its templates and credentials. |
| `TenderAssigneeOverridden` | `iam-membership-events` | `membership-workflow-q` | none (dropped) | A tender assignee override. Execution applies overrides through its node-override endpoint, so the event is dropped. |
| `DepartmentMembershipGranted` | `iam-membership-events` | `membership-workflow-q` | none (dropped) | A department membership grant. Eligibility is a live call, so the event is dropped. |
| `DepartmentMembershipLevelChanged` | `iam-membership-events` | `membership-workflow-q` | none (dropped) | A department level change. Eligibility is a live call, so the event is dropped. |
| `UserDeleted` | `iam-user-events` | `user-wf-q` | execution | A user deletion. Execution vacates the user's active assignments. |
| `UserAvailabilityChanged` | `iam-user-events` | `user-wf-q` | execution | An out-of-office change. Execution pauses or resumes the user's instances. |
| `NotificationCreated` | `notification-events` | `notification-workflow-q` | workflow-stream-gateway | A notification created for one user. The Stream Gateway pushes it to that user's connections for the unread badge and toast. |
| `NotificationRead` | `notification-events` | `notification-workflow-q` | workflow-stream-gateway | A user marked notifications read. The Stream Gateway pushes it so the badge stays in step across the user's tabs and devices. |
| `TenderDocumentIndexed` | `tender-events` | `tender-gateway-q` | workflow-stream-gateway | A document version became searchable. The Stream Gateway pushes it to the readers it names. |
| `TenderDocumentQuarantined` | `tender-events` | `tender-gateway-q` | workflow-stream-gateway | Ingestion quarantined a document version. The Stream Gateway pushes it to the readers it names. |
| `TenderKeyInformationExtracted` | `tender-events` | `tender-gateway-q` | workflow-stream-gateway | The Tender's first Key Tender Information version was recorded. The Stream Gateway pushes it to the readers it names. |
| `TenderKeyInformationReExtracted` | `tender-events` | `tender-gateway-q` | workflow-stream-gateway | A later Key Tender Information version was recorded. The Stream Gateway pushes it to the readers it names. |
| `TenderSectionSubmitted` | `tender-events` | `tender-gateway-q` | workflow-stream-gateway | A Section version was submitted for review. The Stream Gateway pushes it to the readers it names. |
| `TenderSectionReviewed` | `tender-events` | `tender-gateway-q` | workflow-stream-gateway | A review tier passed a Section version. The Stream Gateway pushes it to the readers it names. |
| `TenderSectionReturned` | `tender-events` | `tender-gateway-q` | workflow-stream-gateway | A review tier sent a Section back. The Stream Gateway pushes it to the readers it names. |
| `TenderSectionSourceRemoved` | `tender-events` | `tender-gateway-q` | workflow-stream-gateway | A document version that a Section cites was removed. The Stream Gateway pushes it to the readers it names. |
| `TenderSubmissionIssued` | `tender-events` | `tender-gateway-q` | workflow-stream-gateway | A Submission was recorded as sent. The Stream Gateway pushes it to the readers it names. |
| `TenderSubmissionResponseReceived` | `tender-events` | `tender-gateway-q` | workflow-stream-gateway | The answer to a Submission was recorded. The Stream Gateway pushes it to the readers it names. |
| `DelegationStarted` | `iam.delegation.events` | `delegation-workflow-q` | execution | A delegation start. Execution reroutes the delegator's active assignments to the delegate. |
| `DelegationEnded` | `iam.delegation.events` | `delegation-workflow-q` | execution | A delegation end. Execution restores the assignments tagged with the delegation. |
| `WorkflowTaskCreated` | `wf-workflow-events` | `wf-workflow-dash-q` | workflow-stream-gateway, execution | An Execution Service lifecycle event rendered by the Stream Gateway. Execution dispatches connector tasks from it. |
| `WorkflowTaskClaimed` | `wf-workflow-events` | `wf-workflow-dash-q` | workflow-stream-gateway | An Execution Service lifecycle event rendered by the Stream Gateway. |
| `WorkflowTaskCompleted` | `wf-workflow-events` | `wf-workflow-dash-q` | workflow-stream-gateway | An Execution Service lifecycle event rendered by the Stream Gateway. |
| `WorkflowTaskDeferred` | `wf-workflow-events` | `wf-workflow-dash-q` | workflow-stream-gateway | An Execution Service lifecycle event rendered by the Stream Gateway. |
| `WorkflowTaskReassigned` | `wf-workflow-events` | `wf-workflow-dash-q` | workflow-stream-gateway | An Execution Service lifecycle event rendered by the Stream Gateway. |
| `WorkflowTaskSuperseded` | `wf-workflow-events` | `wf-workflow-dash-q` | workflow-stream-gateway | An Execution Service lifecycle event rendered by the Stream Gateway. |
| `WorkflowTaskFailed` | `wf-workflow-events` | `wf-workflow-dash-q` | workflow-stream-gateway | An Execution Service lifecycle event rendered by the Stream Gateway. |
| `WorkflowTaskSlaWarning` | `wf-workflow-events` | `wf-workflow-dash-q` | workflow-stream-gateway | An Execution Service lifecycle event rendered by the Stream Gateway. |
| `WorkflowTaskSlaBreached` | `wf-workflow-events` | `wf-workflow-dash-q` | workflow-stream-gateway | An Execution Service lifecycle event rendered by the Stream Gateway. |
| `WorkflowInstancePaused` | `wf-workflow-events` | `wf-workflow-dash-q` | workflow-stream-gateway | An Execution Service lifecycle event rendered by the Stream Gateway. |
| `WorkflowInstanceResumed` | `wf-workflow-events` | `wf-workflow-dash-q` | workflow-stream-gateway | An Execution Service lifecycle event rendered by the Stream Gateway. |
| `WorkflowInstanceCancelled` | `wf-workflow-events` | `wf-workflow-dash-q` | workflow-stream-gateway | An Execution Service lifecycle event rendered by the Stream Gateway. |
| `WorkflowInstanceTerminated` | `wf-workflow-events` | `wf-workflow-dash-q` | workflow-stream-gateway | An Execution Service lifecycle event rendered by the Stream Gateway. |
| `WorkflowInstanceDegraded` | `wf-workflow-events` | `wf-workflow-dash-q` | workflow-stream-gateway | An Execution Service lifecycle event rendered by the Stream Gateway. |
| `WorkflowInstanceFailed` | `wf-workflow-events` | `wf-workflow-dash-q` | workflow-stream-gateway | An Execution Service lifecycle event rendered by the Stream Gateway. |
| `WorkflowInstanceFinished` | `wf-workflow-events` | `wf-workflow-dash-q` | workflow-stream-gateway | An Execution Service lifecycle event rendered by the Stream Gateway. |
| `WorkflowInstanceStarted` | `wf-workflow-events` | `wf-workflow-dash-q` | none (dropped) | The creating client knows the start synchronously, so the dashboard does not render it. The queue's filter excludes it and the route drops it if it ever arrives. |
| `WorkflowInstanceForceRouted` | `wf-workflow-events` | `wf-workflow-dash-q` | none (dropped) | An operator-facing event the dashboard does not render. The queue's filter excludes it and the route drops it if it ever arrives. |

### 3.3 Execution Service paths

The Execution Service receives each event on a path named for its category.

| Category | Event types |
| --- | --- |
| `delegation` | `DelegationStarted`, `DelegationEnded` |
| `user-profile` | `UserDeleted`, `UserAvailabilityChanged`, `MembershipRevoked` |
| `tenant` | `TenantStateChanged`, `TenantMembershipsPurged` |
| `workflow-task` | `WorkflowTaskCreated` |

The Definition Service and the Stream Gateway receive every event on the base events path. An event type outside the category table is not sent to the Execution Service.

### 3.4 Events that never reach this consumer

IAM publishes `TenantRoleGranted`, `TenantRoleRevoked`, `MFAReset`, `TenantSeatOverageStarted`, `TenantSeatOverageResolved`, `UserProvisioned`, `UserUpdated` and the tenant lifecycle events on other topics (`iam-tenant-events` and the billing topic) for the Audit, AuthZ, Notification, Realm, Billing and Delegation consumers. None is delivered to a Workflow queue.

The Execution Service publishes 18 event types to `wf-workflow-events` for the audit, notification, Tender and dashboard consumers. The dashboard queue's filter delivers 16 of them (§3.2). `WorkflowInstanceStarted` and `WorkflowInstanceForceRouted` are excluded by the filter and carry an empty route, so a widened filter drops them instead of broadcasting them.

---

## 4. Forwarding and Failure Semantics

1. **Original body.** The consumer forwards the message body exactly as received. A schema-encoded event reaches its target with the payload and `dataschema` intact, and the target decodes it. The consumer decodes nothing.
2. **Authentication.** Each request carries the reserved system identity (`x-user-id` and `x-tenant-roles` set to `iam-system`) and the trace context. The event body is forwarded unmodified. Mutual TLS in the mesh names the consumer, and the target's authorization policy admits it. Outside `dev` and `local` every target address is a scheme, a host and a port and nothing more, https or http naming a port, and the client follows no redirect, so a request reaches only the configured host.
3. **Acknowledgement.** A message is deleted only after every target it was routed to answers 2xx.
4. **Permanent failures.** An answer of 400, 413 or 422 states that the request is malformed and cannot succeed later. When every failing target answers permanently, the consumer sends the original message to the queue's dead-letter queue with a reason naming the target and status, and deletes it from the source queue. If the dead-letter send fails, the message stays on the queue.
5. **Transient failures.** Every other failure, including 401, 403, 404, 408, 429, 5xx and network errors, leaves the message on the queue for redelivery with backoff. A `502` with the code `EVENT_DECODE_FAILED`, answered when an envelope's registry-framed payload cannot be decoded, is one of these. A `401` or `403` from a target is logged at Error with the queue, the target, the status and the event type, because its cause is a wrong caller identity or a policy denial that redelivery does not cure. A permanent answer alongside a transient one is retried, because the transient target still needs the message. The SNS subscriptions into the queues use raw message delivery, as `platform-events` requires; without it the body is an SNS wrapper that no target can read.
6. **Receive threshold.** The consumer handles a message on its first four receives and dead-letters it on the fifth, one below the queues' redrive count of five, so the dead-letter reason is the consumer's own; a message past the threshold is forwarded without another handling attempt. With the default backoff base of 30 seconds a message is handled at 0, 30 seconds, 90 seconds and 210 seconds and dead-lettered at 450 seconds, so a target outage of about three and a half minutes is survived, which covers a rolling deploy of a target, and a longer one dead-letters what arrived during it and needs a redrive from the dead-letter queue. `MAX_RECEIVE_COUNT` (default 4, at least 1) sets the threshold: raising it to 5 extends the survived outage to about seven and a half minutes, and the redrive count of every queue, which infrastructure owns, must be raised above it first, or SQS moves the message before the consumer dead-letters it. Each queue's redrive count stays above the threshold, and an alert fires when any dead-letter queue is not empty, which also covers SQS moving a message itself.
7. **Startup.** A queue without a redrive policy fails startup, as does an unset `APP_ENV` or `AWS_REGION`.
8. **Receive health.** The health endpoint answers 503 until the first receive has succeeded and again when no receive has succeeded for `RECEIVE_STALL_WINDOW` (default two minutes), so a bad rollout never replaces a healthy pod and a consumer that cannot receive, for a denied permission, a wrong queue or a wrong region, stops being ready and is restarted.

---

## 5. Topology File

One file declares the targets, the queues and the routes: a route maps an event type to a list of targets, and an empty list drops the type. Adding a queue, a target or a route is a configuration change. The file states format version 1 and holds only the keys of that format: another version, a missing one or any unknown key fails start-up, because a misspelt routing key would otherwise send every event type to every target and a file written for a later format would be read as this one. The file holds no secrets. The chart's values, the IAM policy and the AsyncAPI contract change together with the example file, and tests fail when they differ.

---

## 6. Configuration

| Variable | Purpose |
| --- | --- |
| `APP_ENV` | Required: `local`, `dev`, `test`, `staging` or `prod`; outside `dev` and `local` every target address must be https, or http naming a port |
| `TOPOLOGY_CONFIG_PATH` | Path to the topology file |
| `AWS_REGION`, `AWS_ENDPOINT_URL` | Region (required) and emulator override |
| `CONSUMER_CONCURRENCY` | Concurrent handlers per queue |
| `VISIBILITY_TIMEOUT`, `DRAIN_TIMEOUT` | Visibility timeout and shutdown grace per consumer |
| `FORWARD_TIMEOUT`, `HANDLER_TIMEOUT` | Per-target request timeout and per-message deadline; the forward timeout does not exceed the handler timeout, which does not exceed the visibility timeout |
| `RETRY_BACKOFF_BASE`, `RETRY_BACKOFF_MAX` | Redelivery backoff, defaults 30 seconds and 5 minutes |
| `MAX_RECEIVE_COUNT` | Receive count above which a message is dead-lettered instead of handled (default `4`, at least 1): four handling attempts, the fifth receive dead-letters. It must stay below every queue's redrive count (infrastructure-owned), or SQS moves the message first |
| `RECEIVE_STALL_WINDOW` | How long without a successful receive before `/readyz` answers 503 (default `2m`) |
| `QUEUE_DEPTH_INTERVAL` | Cadence of the queue-depth metric |
| `HEALTH_PORT` | Health and metrics port |

A malformed number or duration fails startup.

---

## 7. Observability

Service metrics are `workflow_events_consumer_*`: forward attempts by queue, target, result (`ok`, `error`, `skipped`) and status class (`2xx`, `3xx`, `4xx`, `5xx`, `transport` for no answer, `none` for a skipped target), forward duration, and handler duration by result (`ok`, `error`, `dead_lettered`, `dropped`). The consume, dead-letter and queue-depth series are `platform_*` from `platform-events`, and a dead-letter the consumer sends is counted there once. `tenant_id` is never a label. Message bodies are never logged; a malformed body is recorded by size and SHA-256 and kept in the dead-letter queue. Alerts cover forward errors to a target, slow message handling, a failed scrape, failing messages, dead-lettered messages, a non-empty dead-letter queue, a failing receive, a queue backlog and handler panics, and each rule has a test that it stays quiet before its window, fires with its labels and annotations, and clears. The metric registry is generated from a real scrape and checked in CI. The platform's metric linter checks the scrape against the observability registry, and every metric the alerts, dashboards and runbook name; a legacy, deprecated or unregistered name fails CI.

---

## 8. Deployment and Permissions

The service runs under a service account whose role grants, per queue, receive, delete, visibility change and attribute read, and per dead-letter queue, get-queue-URL, send and attribute read. Where the queues use a customer-managed key, the role also needs decrypt on the source queues' key and generate-data-key and decrypt on the dead-letter queues' key, each limited to use through SQS, and each key's policy allows the role. A queue fed by SNS uses SSE-SQS or a customer-managed key whose policy lets SNS generate data keys and decrypt; the AWS-managed SQS key cannot admit SNS. The role grants no publish, storage or registry action.

The chart carries the topology, a pod disruption budget, an autoscaler, a network policy and a service monitor that is on by default. The chart fixes its object names with `fullnameOverride: workflow-events-consumer`, so the Deployment, Service, ServiceAccount and ConfigMap names do not depend on the release name, and the ServiceAccount is the one that the authorization policies of the Definition Service, the Execution Service and the Stream Gateway admit. The pods always run as the ServiceAccount `workflow-events-consumer`, also when `serviceAccount.create` is false, and a different `serviceAccount.name` is refused at render with a message naming the callers' policies. The alerts select the job by a suffix match on that name. The termination grace period exceeds the drain timeout plus the handler deadline. Liveness and readiness use the health endpoint of §4 item 8, and the metrics endpoint serves the same port. The image build never leaves the private-module credential in a layer, and the release build neither reads nor exports a registry cache.

---

## 9. Testing Strategy

Unit tests cover routing, failure classification, the handler's dead-letter decision and configuration validation. Integration tests run against an SQS and SNS emulator and cover routing, redelivery on transient failure, dead-lettering after one delivery on a permanent failure, and a schema-encoded event forwarded unchanged. Drift tests tie the chart, the IAM policy, the AsyncAPI contract and the runbook's tables to the topology example. Contract tests forward every event type the topology routes to the Definition Service, the Execution Service or the Stream Gateway through the real forwarder and hold each request to that service's OpenAPI document (copied under `api/contracts/` and checked against its source by `make contract-check`), and require that every status either document declares for the route is classified: `400`, `413` and `422` dead-letter after one delivery and every other failure is retried. The consumer reads only a target's status, never its error body, so the targets' move to the platform's shared error format changes nothing here. Each copy names the commit it was taken at, and a pin whose commit is not a commit id fails the check, so a malformed pin can never widen the routes compared. The copies are compared with the source's branch named like the branch under test, else its main. Integration tests also confirm that a malformed body never reaches the logs. Chart tests cover the termination grace period, the service monitor and the alert selectors. Start-up tests cover each way the process can fail to start (configuration, telemetry, topology, a health port that cannot be bound), each exiting non-zero after flushing whatever telemetry was set up, and a full start that serves its consumers until a signal. Shutdown tests cover a signal, a consumer that stops with an error and a health server that stops serving, which all drain the consumers and flush telemetry once, and a consumer that does not stop within the grace period, which is reported without blocking the flush. No test orders events by a sleep or a timing margin; each waits on the event it needs. The image is checked to exit non-zero when started without configuration. Fuzz tests check that any topology file that loads is valid, that any target address accepted outside `dev` and `local` names a host, an allowed scheme and nothing more, and that the handler forwards or dead-letters every message body unchanged. Edge tests cover a forward cancelled while the target holds it, an answer body beyond the drain limit, every transient status through the handler, and the boundary values of each setting. An import-direction check enforces the package layering. Source scans fail CI when production code imports a database driver or an SNS or SQS client, publishes or builds an envelope, keeps a ledger, builds an SQS consumer or the dead-letter publisher in more than its one place, or sets up the events metrics outside observability; the lint rules deny the same imports. The local stack and the integration tests use the Floci emulator for SNS and SQS. The coverage gate is 97 percent of statements overall and in each package; the only lower floors are for the package holding the process entry point and for the process-wide telemetry set-up, whose remaining branches cannot run inside a test process.

---

## Appendix A: Design Decisions

| # | Decision | Reason |
| --- | --- | --- |
| 1 | The consumer is the only queue subscriber for the Workflow services | One place owns queue permissions, backoff, the per-message deadline and the consume metrics |
| 2 | The original message body is forwarded | A re-serialised envelope drops unknown fields and breaks schema-encoded payloads |
| 3 | Routes are data in one topology file | A new queue, target or route needs no code change |
| 4 | An empty target list drops an event type | It records that the type is known and deliberately not consumed |
| 5 | Only 400, 413 and 422 are permanent | Those statuses state that the request is malformed; 401, 403 and 404 describe an admission policy or a deployment that a later attempt can fix |
| 6 | A permanent failure is dead-lettered after one delivery | Retrying an identical request cannot succeed and delays the operator's view |
| 7 | The receive threshold is one below the queues' redrive count | The consumer's dead-letter carries the reason; SQS redrive is the backstop |
| 8 | The Execution Service receives only categorised types | It registers one route per category and has no base route |
| 9 | Each target deduplicates for itself | The consumer keeps no state |
| 10 | Readiness depends on successful receives | The library retries a failing receive forever, so only the health endpoint can take a pod that consumes nothing out of service |
| 11 | `APP_ENV` and `AWS_REGION` have no default | A default environment of `dev` would relax the target address rule in production, and a default region signed requests for the wrong queues |
| 12 | Target addresses are https, or http naming a port, outside `dev` and `local`, and redirects are not followed | The in-cluster services serve plain HTTP on 8080, so a request travels in the cluster under the NetworkPolicies and never to another host |
| 13 | The retry window covers a rolling deploy of a target | A shorter window dead-letters every event that arrives while a target restarts |
| 14 | The build credential lives only inside the `RUN` that uses it | A credential in a layer or in an exported cache is readable by anyone who can pull the image or the cache |

---

## Appendix B: Open Items

| # | Item | Owner |
| --- | --- | --- |
| ~~1~~ | ~~`MembershipRevoked` and `TenantMembershipsPurged` are outside `membership-workflow-q`'s subscription filter in IAM Organisation and Membership's AsyncAPI.~~ RESOLVED (rev 1.6): Organisation and Membership LLD rev 2.34 adds both to the filter. The production subscription filter is infrastructure provisioning. | IAM Organisation and Membership |
| 2 | `delegation-workflow-q` and its dead-letter queue (redrive count 5) are to be provisioned, with the subscription to `iam.delegation.events` that the Delegation Service approved in its LLD rev 2.23: raw message delivery, filtered to `DelegationStarted` and `DelegationEnded`, and a queue policy allowing `sqs:SendMessage` from the topic. | Workflow infrastructure |
| 3 | The dead-letter queue name `wf-workflow-dash-q-dlq` follows the `<queue>-dlq` convention and is unconfirmed. The dashboard queue's filter policy is infrastructure provisioning (Stream Gateway LLD Appendix B). | Workflow infrastructure |
| 4 | ~~The Workflow HLD §9.1 and the Execution Service LLD §6.2 state that no subscription filter policy exists, and the Execution Service AsyncAPI lists `MembershipRevoked` under the user topic.~~ RESOLVED (rev 1.1 — the HLD §9.1, the Execution LLD rev 1.76 and the Execution AsyncAPI follow IAM's per-queue filters, the delegation topic and the membership topic). | Workflow documents |
| 5 | Pod autoscaling is CPU and memory based and off by default; scaling on queue depth is an infrastructure option. No admission policy enforces the Cosign signature and the chart deploys by tag. | Workflow infrastructure |
| ~~6~~ | ~~The Tender Service joins the consumer in a later revision, with the Tender and notification topics named in the Stream Gateway LLD §1.~~ RESOLVED (rev 1.20): `tender-gateway-q` carries the Tender Service's ten browser events to the Stream Gateway. | Tender |
| ~~7~~ | ~~The `platform-events` maintainers are asked to confirm the handler-side dead-letter pattern and its metric and permission semantics.~~ RESOLVED (rev 1.7): `SendToDLQ` from the handler with the handler's context, then nil, is the supported route; a dead-letter counts once in the dead-letter series by reason; the threshold must stay below the redrive count only for the library's own forwarding; the publisher needs no queue permission. The consumer runs platform-events v2.2.1, which keeps a message whose dead-letter send failed. | platform-events |
| 8 | GitHub Actions are pinned by tag in every Workflow service; pinning by commit SHA is one change across the services. | Workflow engineering |
| ~~9~~ | ~~The Stream Gateway publishes no internal OpenAPI document for its events endpoint, so the requests forwarded to it are not held to a contract as those to the Definition Service and the Execution Service are.~~ RESOLVED (rev 1.17): the contract tests of §9 hold the requests forwarded to the Stream Gateway and its declared statuses to its OpenAPI document. | Stream Gateway |
| ~~10~~ | ~~The category paths of §3.3 are tested against the Execution Service's router in its own repository; this repository has no cross-repository contract test.~~ Closed 2026-10-13: the contract tests of §9 hold the forwarded paths and the declared statuses to both services' specs. | Workflow engineering |
| 11 | `notification-workflow-q` and its dead-letter queue `notification-workflow-q-dlq` (redrive count 5) are to be provisioned, with the subscription to `notification-events`: raw message delivery, filtered on `EventType` to `NotificationCreated` and `NotificationRead`. The queue policy allows `sqs:SendMessage` only from the topic, with an `aws:SourceArn` `ArnEquals` condition on the `notification-events` ARN, as IAM's AsyncAPI requires of its subscribers. Notification creates the topic and adds this subscription to its topic access policy; it shares the topic ARN in staging during its build weeks 1 and 2, and needs this queue's ARN, or the IAM principal that creates the subscription, in return. The consumer does not start on the queue until it exists. | Workflow infrastructure; Notification |
| 12 | `tender-gateway-q` and its dead-letter queue `tender-gateway-q-dlq` (redrive count 5) are to be provisioned, with the subscription to the Tender Service's `tender-events` topic: raw message delivery, filtered on `EventType` to the ten types of §3.1, and a queue policy that allows `sqs:SendMessage` only from that topic. | Workflow infrastructure |
