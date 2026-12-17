#!/usr/bin/env bash
# Floci ready-hook (mounted at /etc/floci/init/ready.d/) — provisions the same
# 3 topic -> queue(+DLQ) triples used in config/topology.local.yaml and the
# integration test fixture (test/fixtures/floci_snssqs.go).
set -euo pipefail

REGION=us-east-1

# The AWS CLI of the floci compat image defaults to us-east-1 whatever FLOCI_DEFAULT_REGION says,
# and floci treats a region as an isolation boundary, so pin both variables.
export AWS_DEFAULT_REGION="$REGION"
export AWS_REGION="$REGION"

queue_arn() {
  local url
  url=$(aws sqs get-queue-url --queue-name "$1" --query 'QueueUrl' --output text)
  aws sqs get-queue-attributes --queue-url "$url" \
    --attribute-names QueueArn --query 'Attributes.QueueArn' --output text
}

create_topology() {
  local topic_name="$1" queue_name="$2" dlq_name="$3" events="$4"

  aws sqs create-queue --queue-name "$dlq_name" >/dev/null
  local dlq_arn
  dlq_arn=$(queue_arn "$dlq_name")

  # --attributes takes a JSON object of Attribute Name -> String; RedrivePolicy's
  # own value is itself JSON, so its quotes must be escaped to embed it as a
  # string inside the outer JSON — not passed via the Key=Value shorthand
  # (which breaks on the embedded commas).
  local redrive_policy redrive_policy_escaped queue_attrs
  redrive_policy=$(printf '{"deadLetterTargetArn":"%s","maxReceiveCount":"5"}' "$dlq_arn")
  redrive_policy_escaped=$(printf '%s' "$redrive_policy" | sed 's/"/\\"/g')
  queue_attrs=$(printf '{"RedrivePolicy":"%s"}' "$redrive_policy_escaped")

  aws sqs create-queue --queue-name "$queue_name" --attributes "$queue_attrs" >/dev/null
  local q_arn
  q_arn=$(queue_arn "$queue_name")

  local topic_arn
  topic_arn=$(aws sns create-topic --name "$topic_name" --query 'TopicArn' --output text)

  local filter_policy subscribe_attrs
  filter_policy=$(printf '{"EventType":[%s]}' "$events")
  subscribe_attrs=$(printf '{"RawMessageDelivery":"true","FilterPolicy":"%s"}' "$(printf '%s' "$filter_policy" | sed 's/"/\\"/g')")
  aws sns subscribe \
    --topic-arn "$topic_arn" \
    --protocol sqs \
    --notification-endpoint "$q_arn" \
    --attributes "$subscribe_attrs" >/dev/null

  echo "provisioned $topic_name -> $queue_name (+ $dlq_name)"
}

create_topology iam-membership-events membership-workflow-q membership-workflow-q-dlq \
  '"TenderAssigneeOverridden","DepartmentMembershipGranted","DepartmentMembershipRevoked","DepartmentMembershipLevelChanged","TenantStateChanged","MembershipRevoked","TenantMembershipsPurged"'
create_topology iam-user-events user-wf-q user-wf-q-dlq '"UserAvailabilityChanged","UserDeleted"'
# SNS topic names cannot contain a dot, so the local stack gets the hyphenated spelling of IAM's iam.delegation.events.
create_topology iam-delegation-events delegation-workflow-q delegation-workflow-q-dlq '"DelegationStarted","DelegationEnded"'
create_topology notification-events notification-workflow-q notification-workflow-q-dlq '"NotificationCreated","NotificationRead"'
create_topology tender-events tender-gateway-q tender-gateway-q-dlq \
  '"TenderDocumentIndexed","TenderDocumentQuarantined","TenderKeyInformationExtracted","TenderKeyInformationReExtracted","TenderSectionSubmitted","TenderSectionReviewed","TenderSectionReturned","TenderSectionSourceRemoved","TenderSubmissionIssued","TenderSubmissionResponseReceived"'

echo "Floci topology ready."
