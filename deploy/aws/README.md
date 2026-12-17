# IRSA wiring for workflow-events-consumer

The service consumes SQS and sends to dead-letter queues; it never publishes to SNS and never touches S3 or Glue. `policy.json` has two statements: consume and read attributes on each queue of `config/topology.yaml`, and send plus read attributes on each queue's dead-letter queue, named `<queue>-dlq`. Adding a queue to the topology adds both ARNs here, and a test fails when the policy and the topology example differ.

## Encrypted queues

Queues with SSE-SQS need no KMS permission. Queues with a customer-managed KMS key need `policy-kms.json` attached as well, with the key ARNs filled in:

- `kms:Decrypt` on the source queues' key, to receive;
- `kms:GenerateDataKey` and `kms:Decrypt` on the dead-letter queues' key, to send a dead-letter.

Both statements are limited to use through SQS (`kms:ViaService`). Each key's own policy must allow the role as well. The source queues are fed by SNS, so their key's policy must also let `sns.amazonaws.com` call `kms:GenerateDataKey` and `kms:Decrypt`; the AWS-managed `alias/aws/sqs` key cannot be given that, so an SNS-fed queue uses SSE-SQS or a customer-managed key. A test fails when `policy-kms.json` loses either statement.

## Setup

1. Create the IAM policy from `policy.json`:

   ```bash
   aws iam create-policy \
     --policy-name workflow-events-consumer-sqs-consume \
     --policy-document file://policy.json
   ```

   With customer-managed queue keys, create `policy-kms.json` the same way (see Encrypted queues).

2. Create an IAM role trusted by your cluster's OIDC provider, attach the
   policy above, and annotate the chart's ServiceAccount with the role ARN:

   ```yaml
   serviceAccount:
     annotations:
       eks.amazonaws.com/role-arn: arn:aws:iam::<account-id>:role/workflow-events-consumer
   ```

3. Verify: attach an ephemeral debug container that has the AWS CLI, since the service image has no shell:
   `kubectl debug -it pod/<pod> --image=amazon/aws-cli --target=event-consumer -- sts get-caller-identity`
   resolves to the expected role. The role must not be able to call `sns:Publish` or any S3 or Glue action.

## Provisioning `notification-workflow-q`

**Owner:** Workflow infrastructure. **Depends on:** Notification's `notification-events` topic ARN (they share it in staging during their build weeks 1–2). Do staging first, then prod.

### Values

| Item | Value |
|---|---|
| Source queue | `notification-workflow-q` |
| Dead-letter queue | `notification-workflow-q-dlq` (the `<queue>-dlq` convention the consumer's IAM policy assumes) |
| Topic | `arn:aws:sns:<region>:<notification-account-id>:notification-events` |
| Subscription filter | `EventType` in `NotificationCreated`, `NotificationRead` |
| Redrive count | 5 |
| Visibility timeout | 30 s (the consumer's handler timeout is 20 s and must stay below it) |
| Retention | source 4 days, DLQ 14 days (suggested) |

### Steps

**1. Create the dead-letter queue first**, then the source queue pointing at it.

```bash
aws sqs create-queue --queue-name notification-workflow-q-dlq \
  --attributes MessageRetentionPeriod=1209600

DLQ_ARN=$(aws sqs get-queue-attributes --queue-url <dlq-url> \
  --attribute-names QueueArn --query Attributes.QueueArn --output text)

aws sqs create-queue --queue-name notification-workflow-q --attributes '{
  "VisibilityTimeout":"30",
  "MessageRetentionPeriod":"345600",
  "RedrivePolicy":"{\"deadLetterTargetArn\":\"'$DLQ_ARN'\",\"maxReceiveCount\":\"5\"}"
}'
```

The consumer dead-letters permanent failures itself and retries transient ones. Its own receive threshold (`MAX_RECEIVE_COUNT`, default 4) must stay below this redrive count of 5.

**2. Encryption.** Use SSE-SQS (`SqsManagedSseEnabled=true`), which needs no KMS permission. If you use a customer-managed key instead, then:

- the key policy must let `sns.amazonaws.com` call `kms:GenerateDataKey` and `kms:Decrypt`;
- attach `deploy/aws/policy-kms.json` to the consumer role with the key ARNs filled in;
- do not use `alias/aws/sqs`, because it cannot grant SNS access.

**3. Queue policy:** allow only the topic to send, with the `aws:SourceArn` condition Notification expects.

```json
{
  "Version": "2012-10-17",
  "Statement": [{
    "Sid": "AllowNotificationEventsTopic",
    "Effect": "Allow",
    "Principal": { "Service": "sns.amazonaws.com" },
    "Action": "sqs:SendMessage",
    "Resource": "arn:aws:sqs:<region>:<account-id>:notification-workflow-q",
    "Condition": { "ArnEquals": { "aws:SourceArn": "arn:aws:sns:<region>:<notification-account-id>:notification-events" } }
  }]
}
```

Apply it with `aws sqs set-queue-attributes --queue-url <url> --attributes Policy=file://queue-policy.json` (the file must hold the escaped JSON string form, or use the console).

**4. Subscribe the queue to the topic.** Raw delivery, so the consumer forwards the original envelope unchanged.

```bash
aws sns subscribe --topic-arn <topic-arn> --protocol sqs \
  --notification-endpoint arn:aws:sqs:<region>:<account-id>:notification-workflow-q \
  --attributes '{"RawMessageDelivery":"true","FilterPolicy":"{\"EventType\":[\"NotificationCreated\",\"NotificationRead\"]}"}'
```

Notification must have added this queue's subscription to the topic's access policy first, or the subscribe call is refused. If the topic is in another account, the subscription stays pending until it is confirmed on the topic side.

**5. Consumer IAM.** `deploy/aws/policy.json` already lists the new queue and DLQ ARNs, so publish a new policy version and let the role pick it up:

```bash
aws iam create-policy-version --policy-arn <policy-arn> \
  --policy-document file://deploy/aws/policy.json --set-as-default
```

**6. Deploy the consumer and the gateway together**, only now. The consumer will not start on the queue if it doesn't exist. The Helm topology and the gateway's routing section are already merged.

**7. Hand-offs:**

- Send Notification the **queue ARN** (and the IAM principal that created the subscription, if they ask) for their topic policy.
- Get the topic ARN from Notification and confirm the subscription shows as confirmed.

### Verify in staging

1. `aws sns get-subscription-attributes` shows `RawMessageDelivery=true` and the filter above, and the subscription is confirmed.
2. Have Notification publish a `NotificationCreated` for a test user. The consumer logs a successful forward to `workflow-stream-gateway`, the queue's depth returns to 0, and the DLQ stays empty.
3. A browser connected as that test user receives the SSE event `notification.NotificationCreated`.
4. Publish an event outside the filter, such as `NotificationDeliveryFailed`: it never reaches the queue.
5. Check `/readyz` on the consumer is 200 after it starts on the new queue.

### Rollback of this queue

Delete the SNS subscription first, which stops delivery, then redeploy the previous consumer and gateway. The queue can be left in place. Messages already in the DLQ can be redriven to the source queue once the cause is fixed (consumer runbook, "Replaying a dead-lettered message").

### Local stack

`scripts/init-floci.sh` already provisions this queue, DLQ and filtered subscription for local runs, so no local steps are needed.

### Assumptions to check

- **Account ids:** the ARNs and policy use placeholders. Whether Notification's topic is in the same AWS account as ours is not known.
- **CLI quoting:** the filter and raw-delivery shape matches `init-floci.sh`, but the exact CLI quoting above has not been run against a real AWS account.

## Provisioning `tender-gateway-q`

The steps are those of `notification-workflow-q` above with the values below. Create the queue, its dead-letter queue and the subscription before the consumer is deployed with this topology, because it does not start on a queue that is not there. Deploy the consumer and the Stream Gateway together.

| Item | Value |
|---|---|
| Source queue | `tender-gateway-q` |
| Dead-letter queue | `tender-gateway-q-dlq` |
| Topic | `arn:aws:sns:<region>:<tender-account-id>:tender-events`, the Tender Service's topic |
| Subscription filter | `EventType` in `TenderDocumentIndexed`, `TenderDocumentQuarantined`, `TenderKeyInformationExtracted`, `TenderKeyInformationReExtracted`, `TenderSectionSubmitted`, `TenderSectionReviewed`, `TenderSectionReturned`, `TenderSectionSourceRemoved`, `TenderSubmissionIssued`, `TenderSubmissionResponseReceived` |
| Raw message delivery | on |
| Redrive count, visibility timeout, retention | 5; 30 s; source 4 days, DLQ 14 days (suggested) |
| Queue policy | `sqs:SendMessage` for `sns.amazonaws.com`, limited by `aws:SourceArn` to the topic above |
| Consumer IAM | `policy.json` lists both queues |

To verify, publish a `TenderDocumentIndexed` that names a test user in `recipients`. A browser connected as that user receives the SSE event `tender.TenderDocumentIndexed`, and the dead-letter queue stays empty.

## Rollback

Removing the IRSA annotation (or the role's policy attachment) immediately
revokes access on the next credential refresh (~15 min, or immediately if
the pod restarts) — no data-plane change needed on this service's side.
