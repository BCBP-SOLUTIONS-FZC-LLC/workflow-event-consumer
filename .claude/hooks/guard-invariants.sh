#!/usr/bin/env bash
# PreToolUse guard (Edit|Write|MultiEdit): blocks edits that CI would reject later.
# Exit 2 = block; stderr is fed back to Claude as the reason.
#   1. .env                    local secrets and config; edit .env.example instead.
#   2. check-database-access.sh   this service has no database: no driver, pool or platform-pgcommon.
#   3. check-events-platform.sh   no SNS/SQS SDK, no outbox or inbox, no publisher, no built envelope,
#                                 one SQS consumer seam and one dead-letter publisher.
#   4. Platform libraries      log, log/slog, zap, otel sdk/exporters, prometheus/client_golang (outside internal/observability).
#   5. .go-arch-lint.yml       topology, forwarder and consumer importing the config or cmd.
# Only the text being written is checked (Write content, Edit new_string).
# Fails closed: any unexpected error (missing jq, bad JSON) blocks the edit.
# Best-effort only: file changes made through Bash are not seen; CI and `make platform-guards` are the gate.
set -euo pipefail
trap 'echo "guard-invariants.sh failed unexpectedly (line $LINENO); edit blocked. Install jq or fix the hook." >&2; exit 2' ERR

command -v jq >/dev/null || { echo "guard-invariants.sh needs jq (brew install jq); edit blocked." >&2; exit 2; }

input=$(cat)
file=$(jq -r '.tool_input.file_path // empty' <<<"$input")
[ -z "$file" ] && exit 0

case "$file" in /*) ;; *) file="${CLAUDE_PROJECT_DIR:-$PWD}/$file" ;; esac
dir=$(dirname "$file")
while [ ! -d "$dir" ]; do dir=$(dirname "$dir"); done
file="$(cd "$dir" && pwd -P)${file#"$dir"}"
path="/${file#/}"
base=$(basename "$path")

content=$(jq -r '[.tool_input.content, .tool_input.new_string, (.tool_input.edits // [] | .[].new_string)] | map(select(. != null)) | join("\n")' <<<"$input")
code=$(grep -v '^[[:space:]]*//' <<<"$content" || true)

block() { echo "Blocked ($1): $2" >&2; exit 2; }

# 1. .env
[[ "$base" == ".env" ]] && block ".env" ".env holds local config and secrets and is not edited by Claude. Edit .env.example instead, or ask the user to change .env."

is_prod_go=false
if [[ "$path" == *.go && "$path" != *_test.go && ( "$path" == */cmd/* || "$path" == */internal/* ) && "$path" != */test/* ]]; then
  is_prod_go=true
fi

if $is_prod_go; then
  # 2. check-database-access.sh
  if grep -Eq '"(database/sql|github\.com/lib/pq|github\.com/jmoiron/sqlx|github\.com/jackc/pgx/v5[^"]*|github\.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon[^"]*)"' <<<"$code"; then
    block "check-database-access" "this service keeps no state and no inbox; each target deduplicates for itself. A database would go through platform-pgcommon, and the guard scripts change with it."
  fi
  # 3. check-events-platform.sh
  if grep -Eq '"github\.com/aws/aws-sdk-go-v2/service/(sns|sqs)(/[a-z0-9]+)*"' <<<"$code"; then
    block "check-events-platform" "queues are read and dead-lettered through platform-events (events.NewSQSConsumer, events.NewSQSDLQPublisher); this service imports no SNS or SQS SDK."
  fi
  if grep -Eq '"github\.com/BCBP-SOLUTIONS-FZC-LLC/platform-events/v2/pkg/(outbox|inbox)"|\bevents\.(NewSNSPublisher|NewEnvelope)[[:space:]]*\(' <<<"$code"; then
    block "check-events-platform" "the consumer publishes no events and keeps no ledger; it forwards each envelope unmodified."
  fi
  if grep -Eq '\bevents\.Envelope(\[[^]]*\])?\{[[:space:]]*[^}[:space:]]' <<<"$code"; then
    block "check-events-platform" "an envelope is only received, never built."
  fi
  if [[ "$path" != */internal/consumer/queue.go ]] && grep -Eq '\bevents\.NewSQS(Batch)?Consumer(WithClient)?[[:space:]]*\(' <<<"$code"; then
    block "check-events-platform" "an SQS consumer is built only in internal/consumer/queue.go."
  fi
  if [[ "$path" != */cmd/event-consumer/deps.go ]] && grep -Eq '\bevents\.NewSQSDLQPublisher(WithClient)?[[:space:]]*\(' <<<"$code"; then
    block "check-events-platform" "the dead-letter publisher is built only in cmd/event-consumer/deps.go."
  fi
  if [[ "$path" != */internal/observability/* ]] && grep -Eq '\bevents\.InitMetrics[[:space:]]*\(' <<<"$code"; then
    block "check-events-platform" "events.InitMetrics is called only from internal/observability."
  fi
  # 4. Platform libraries
  if grep -Eq '"(log|log/slog|go\.uber\.org/zap)"' <<<"$code"; then
    block "platform-libraries" "logs go through platform-gincommon's logger only."
  fi
  if grep -Eq '"go\.opentelemetry\.io/otel/(sdk|exporters)[^"]*"' <<<"$code"; then
    block "platform-libraries" "the tracing pipeline is initialised by platform-gincommon only."
  fi
  if [[ "$path" != */internal/observability/* ]] && grep -Eq '"github\.com/prometheus/client_golang[^"]*"' <<<"$code"; then
    block "platform-libraries" "collectors are built in internal/observability with platform-gincommon constructors."
  fi
  # 5. Import direction
  if [[ "$path" == */internal/topology/* || "$path" == */internal/forwarder/* || "$path" == */internal/consumer/* ]]; then
    hits=$(grep -Eo '"github\.com/BCBP-SOLUTIONS-FZC-LLC/workflow-events-consumer/(internal/config|cmd)[^"]*"' <<<"$code" || true)
    if [ -n "$hits" ]; then
      block "arch-lint" "topology, forwarder and consumer never import the config or cmd ($(tr '\n' ' ' <<<"$hits")); cmd wires them."
    fi
  fi
fi

exit 0
