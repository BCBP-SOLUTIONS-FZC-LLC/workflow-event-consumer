#!/usr/bin/env bash
# Enforces the Enterprise Platform Events Standard for the Event Consumer: every SQS receive,
# dead-letter and envelope goes through platform-events, each seam is built in exactly one place, and
# the consumer publishes nothing and keeps no ledger of its own.
#
# Rules:
#   1. No aws-sdk-go-v2 sns or sqs import: queues are read and dead-lettered through platform-events.
#   2. No platform-events outbox or inbox import, no events.NewSNSPublisher and no events.NewEnvelope:
#      envelopes are forwarded unmodified, and each target deduplicates for itself.
#   3. No non-empty events.Envelope struct literal: an envelope is only ever received.
#   4. events.NewSQSConsumer (and the batch consumer) is called only in internal/consumer/queue.go,
#      and events.NewSQSDLQPublisher only in cmd/event-consumer/deps.go: one consumer per queue, one
#      dead-letter publisher.
#   5. events.InitMetrics (the platform-events metrics identity) is called only from
#      internal/observability.
#
# Scope: cmd/ and internal/, production Go files. GUARD_ROOT overrides the checkout to scan.
set -euo pipefail

root="${GUARD_ROOT:-$(cd "$(dirname "$0")/../.." && pwd)}"
cd "$root"
failed=0

scan() {
  grep -rnE --include='*.go' --exclude='*_test.go' "$1" cmd internal 2>/dev/null || true
}

report() {
  local hits="$1" rule="$2"
  if [ -n "$hits" ]; then
    echo "✗ events platform: $rule" >&2
    echo "$hits" >&2
    failed=1
  fi
}

report "$(scan '"github\.com/aws/aws-sdk-go-v2/service/(sns|sqs)"')" \
  "no SNS or SQS client; queues are read and dead-lettered through platform-events"
report "$(scan '"github\.com/BCBP-SOLUTIONS-FZC-LLC/platform-events/v2/pkg/(outbox|inbox)"|events\.(NewSNSPublisher|NewEnvelope)\(')" \
  "the consumer publishes no events and keeps no ledger; envelopes are forwarded unmodified"
report "$(scan 'events\.Envelope(\[[^]]*\])?\{[^}]')" \
  "an envelope is only received, never built"
report "$(scan 'events\.(NewSQSConsumer|NewSQSConsumerWithClient|NewSQSBatchConsumer|NewSQSBatchConsumerWithClient)\(' | grep -v '^internal/consumer/queue\.go:' || true)" \
  "an SQS consumer is built only in internal/consumer/queue.go"
report "$(scan 'events\.NewSQSDLQPublisher(WithClient)?\(' | grep -v '^cmd/event-consumer/deps\.go:' || true)" \
  "the dead-letter publisher is built only in cmd/event-consumer/deps.go"
report "$(scan 'events\.InitMetrics\(' | grep -v '^internal/observability/' || true)" \
  "events.InitMetrics is called only from internal/observability"

if [ "$failed" != 0 ]; then
  exit 1
fi
echo "✓ events platform: every receive, dead-letter and envelope goes through platform-events, each built in one place"
