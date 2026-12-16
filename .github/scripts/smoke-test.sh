#!/usr/bin/env bash
# Smoke test of the built image: the docker-compose stack (Floci SNS/SQS,
# the real Definition and Execution services, the consumer) starts, the consumer becomes ready after
# receiving from every queue, and an event published to SNS is accepted by
# the target its route names and never reaches the other one.
set -euo pipefail

cd "$(dirname "$0")/../.."

: "${GO_PRIVATE_TOKEN:?GO_PRIVATE_TOKEN is required to build the images}"
token_file=$(mktemp "$PWD/.smoke-go-private-token.XXXXXX")
printf '%s' "$GO_PRIVATE_TOKEN" >"$token_file"
export GO_PRIVATE_TOKEN_FILE="$token_file"

cleanup() {
  status=$?
  if [ "$status" -ne 0 ]; then
    docker compose logs --no-color app execution definition | tail -n 80 || true
  fi
  docker compose down -v --remove-orphans >/dev/null 2>&1 || true
  rm -f "$token_file"
  exit "$status"
}
trap cleanup EXIT

docker compose up -d --build --wait

wait_ready() {
  for _ in $(seq 1 60); do
    if curl -fsS "http://localhost:$2/readyz" >/dev/null 2>&1; then
      echo "smoke: the $1 is ready"
      return 0
    fi
    sleep 2
  done
  echo "smoke: the $1 never became ready"
  return 1
}
wait_ready "Definition Service" 8091
wait_ready "Execution Service" 8090
wait_ready consumer 8082

id=$(uuidgen | tr '[:upper:]' '[:lower:]')
body=$(printf '{"id":"%s","type":"DepartmentMembershipRevoked","source":"iam","time":"%s","tenant_id":"%s","data":{"user_id":"%s","department_id":"%s","role":"reviewer"}}' \
  "$id" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$(uuidgen)" "$(uuidgen)" "$(uuidgen)")
docker compose exec -T floci aws sns publish --region us-east-1 \
  --topic-arn arn:aws:sns:us-east-1:000000000000:iam-membership-events \
  --message "$body" \
  --message-attributes '{"EventType":{"DataType":"String","StringValue":"DepartmentMembershipRevoked"}}' >/dev/null

# The stack is new and this is its only event, so a request on a target's event route is this event.
event_requests() {
  docker compose logs --no-color "$1" | grep http_request | grep -F '/api/v1/internal/events' || true
}

for _ in $(seq 1 30); do
  if event_requests definition | grep -qE '"status": ?200'; then
    delivered=1
    break
  fi
  sleep 2
done
[ "${delivered:-0}" = 1 ] || { echo "smoke: the Definition Service never accepted event $id"; exit 1; }
if [ -n "$(event_requests execution)" ]; then
  echo "smoke: event $id reached the Execution Service, which its route does not name"
  exit 1
fi
echo "smoke: event $id was accepted by the Definition Service and not sent to the Execution Service"
