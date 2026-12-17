//go:build integration

package fixtures

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	snstypes "github.com/aws/aws-sdk-go-v2/service/sns/types"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	sqstypes "github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

type TopicQueue struct {
	Name     string
	QueueURL string
	DLQURL   string
}

type FlociSNSSQS struct {
	Container   testcontainers.Container
	EndpointURL string
	SNSClient   *sns.Client
	SQSClient   *sqs.Client
	Queues      map[string]TopicQueue
}

var Topologies = []struct {
	Topic  string
	Queue  string
	DLQ    string
	Events []string
}{
	{Topic: "iam-membership-events", Queue: "membership-workflow-q", DLQ: "membership-workflow-q-dlq", Events: []string{
		"TenderAssigneeOverridden", "DepartmentMembershipGranted", "DepartmentMembershipRevoked", "DepartmentMembershipLevelChanged",
		"TenantStateChanged", "MembershipRevoked", "TenantMembershipsPurged",
	}},
	{Topic: "iam-user-events", Queue: "user-wf-q", DLQ: "user-wf-q-dlq", Events: []string{"UserAvailabilityChanged", "UserDeleted"}},
	{Topic: "notification-events", Queue: "notification-workflow-q", DLQ: "notification-workflow-q-dlq", Events: []string{"NotificationCreated", "NotificationRead"}},
	{Topic: "tender-events", Queue: "tender-gateway-q", DLQ: "tender-gateway-q-dlq", Events: []string{
		"TenderDocumentIndexed", "TenderDocumentQuarantined", "TenderKeyInformationExtracted", "TenderKeyInformationReExtracted", "TenderSectionSubmitted",
		"TenderSectionReviewed", "TenderSectionReturned", "TenderSectionSourceRemoved", "TenderSubmissionIssued", "TenderSubmissionResponseReceived",
	}},
}

const FlociImage = "floci/floci:2.6.0-compat"

func NewFlociSNSSQS(ctx context.Context, t *testing.T) *FlociSNSSQS {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping integration test — requires Docker (-short skips)")
	}

	req := testcontainers.ContainerRequest{
		Image:        FlociImage,
		ExposedPorts: []string{"4566/tcp"},
		Env:          map[string]string{"FLOCI_DEFAULT_REGION": "us-east-1"},
		WaitingFor: wait.ForHTTP("/_floci/health").
			WithPort("4566/tcp").
			WithStartupTimeout(90 * time.Second),
	}
	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: req,
		Started:          true,
	})
	if err != nil {
		t.Fatalf("NewFlociSNSSQS: start container: %v", err)
	}
	t.Cleanup(func() { _ = container.Terminate(context.Background()) })

	host, err := container.Host(ctx)
	if err != nil {
		t.Fatalf("NewFlociSNSSQS: host: %v", err)
	}
	mappedPort, err := container.MappedPort(ctx, "4566")
	if err != nil {
		t.Fatalf("NewFlociSNSSQS: port: %v", err)
	}
	endpointURL := fmt.Sprintf("http://%s:%s", host, mappedPort.Port())

	awsCfg, err := awsconfig.LoadDefaultConfig(ctx,
		awsconfig.WithRegion("us-east-1"),
		awsconfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider("test", "test", ""),
		),
	)
	if err != nil {
		t.Fatalf("NewFlociSNSSQS: aws config: %v", err)
	}

	snsClient := sns.NewFromConfig(awsCfg, func(o *sns.Options) {
		o.BaseEndpoint = aws.String(endpointURL)
	})
	sqsClient := sqs.NewFromConfig(awsCfg, func(o *sqs.Options) {
		o.BaseEndpoint = aws.String(endpointURL)
	})

	ls := &FlociSNSSQS{
		Container:   container,
		EndpointURL: endpointURL,
		SNSClient:   snsClient,
		SQSClient:   sqsClient,
		Queues:      make(map[string]TopicQueue),
	}

	for _, topo := range Topologies {
		topicOut, err := snsClient.CreateTopic(ctx, &sns.CreateTopicInput{Name: aws.String(topo.Topic)})
		if err != nil {
			t.Fatalf("NewFlociSNSSQS: CreateTopic %s: %v", topo.Topic, err)
		}
		queueURL, dlqURL := createQueueWithDLQAndSubscribe(ctx, t, snsClient, sqsClient, aws.ToString(topicOut.TopicArn), topo.Queue, topo.DLQ, topo.Events)
		ls.Queues[topo.Topic] = TopicQueue{Name: topo.Queue, QueueURL: queueURL, DLQURL: dlqURL}
	}

	return ls
}

func createQueueWithDLQAndSubscribe(
	ctx context.Context, t *testing.T,
	snsClient *sns.Client, sqsClient *sqs.Client,
	topicARN, queueName, dlqName string, events []string,
) (string, string) {
	t.Helper()

	dlqOut, err := sqsClient.CreateQueue(ctx, &sqs.CreateQueueInput{QueueName: aws.String(dlqName)})
	if err != nil {
		t.Fatalf("createQueueWithDLQAndSubscribe: CreateQueue %s: %v", dlqName, err)
	}
	dlqURL := aws.ToString(dlqOut.QueueUrl)
	dlqARN := queueARN(ctx, t, sqsClient, dlqURL)

	redrivePolicy, _ := json.Marshal(map[string]string{
		"deadLetterTargetArn": dlqARN,
		"maxReceiveCount":     "5",
	})

	queueOut, err := sqsClient.CreateQueue(ctx, &sqs.CreateQueueInput{
		QueueName: aws.String(queueName),
		Attributes: map[string]string{
			"RedrivePolicy": string(redrivePolicy),
		},
	})
	if err != nil {
		t.Fatalf("createQueueWithDLQAndSubscribe: CreateQueue %s: %v", queueName, err)
	}
	queueURL := aws.ToString(queueOut.QueueUrl)
	queueArn := queueARN(ctx, t, sqsClient, queueURL)

	filterPolicy, _ := json.Marshal(map[string][]string{"EventType": events})
	if _, err := snsClient.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn: aws.String(topicARN),
		Protocol: aws.String("sqs"),
		Endpoint: aws.String(queueArn),
		Attributes: map[string]string{
			"RawMessageDelivery": "true",
			"FilterPolicy":       string(filterPolicy),
		},
	}); err != nil {
		t.Fatalf("createQueueWithDLQAndSubscribe: Subscribe %s -> %s: %v", queueName, topicARN, err)
	}

	return queueURL, dlqURL
}

func queueARN(ctx context.Context, t *testing.T, sqsClient *sqs.Client, queueURL string) string {
	t.Helper()
	attr, err := sqsClient.GetQueueAttributes(ctx, &sqs.GetQueueAttributesInput{
		QueueUrl:       aws.String(queueURL),
		AttributeNames: []sqstypes.QueueAttributeName{sqstypes.QueueAttributeNameQueueArn},
	})
	if err != nil {
		t.Fatalf("queueARN: GetQueueAttributes %s: %v", queueURL, err)
	}
	return attr.Attributes[string(sqstypes.QueueAttributeNameQueueArn)]
}

func (ls *FlociSNSSQS) Publish(ctx context.Context, t *testing.T, topic string, body []byte) {
	t.Helper()
	tq, ok := ls.Queues[topic]
	if !ok {
		t.Fatalf("Publish: unknown topic %s", topic)
	}
	topicOut, err := ls.SNSClient.CreateTopic(ctx, &sns.CreateTopicInput{Name: aws.String(topic)})
	if err != nil {
		t.Fatalf("Publish: CreateTopic %s: %v", topic, err)
	}
	var envelope struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal(body, &envelope)
	if _, err := ls.SNSClient.Publish(ctx, &sns.PublishInput{
		TopicArn: topicOut.TopicArn,
		Message:  aws.String(string(body)),
		MessageAttributes: map[string]snstypes.MessageAttributeValue{
			"EventType": {DataType: aws.String("String"), StringValue: aws.String(envelope.Type)},
		},
	}); err != nil {
		t.Fatalf("Publish: %s (queue %s): %v", topic, tq.Name, err)
	}
}

func (ls *FlociSNSSQS) SendToQueue(ctx context.Context, t *testing.T, topic string, body []byte) {
	t.Helper()
	tq, ok := ls.Queues[topic]
	if !ok {
		t.Fatalf("SendToQueue: unknown topic %s", topic)
	}
	if _, err := ls.SQSClient.SendMessage(ctx, &sqs.SendMessageInput{QueueUrl: aws.String(tq.QueueURL), MessageBody: aws.String(string(body))}); err != nil {
		t.Fatalf("SendToQueue: %s: %v", tq.Name, err)
	}
}

func (ls *FlociSNSSQS) DrainQueue(ctx context.Context, t *testing.T, queueURL string) []string {
	t.Helper()
	var bodies []string
	for {
		out, err := ls.SQSClient.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
			QueueUrl:            aws.String(queueURL),
			MaxNumberOfMessages: 10,
			WaitTimeSeconds:     0,
		})
		if err != nil {
			t.Fatalf("DrainQueue: ReceiveMessage: %v", err)
		}
		if len(out.Messages) == 0 {
			break
		}
		for _, m := range out.Messages {
			bodies = append(bodies, aws.ToString(m.Body))
			if _, delErr := ls.SQSClient.DeleteMessage(ctx, &sqs.DeleteMessageInput{
				QueueUrl:      aws.String(queueURL),
				ReceiptHandle: m.ReceiptHandle,
			}); delErr != nil {
				t.Logf("DrainQueue: DeleteMessage warning: %v", delErr)
			}
		}
	}
	return bodies
}

func (ls *FlociSNSSQS) ApproximateReceiveCount(ctx context.Context, t *testing.T, queueURL string) int {
	t.Helper()
	out, err := ls.SQSClient.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
		QueueUrl:                    aws.String(queueURL),
		MaxNumberOfMessages:         1,
		WaitTimeSeconds:             0,
		MessageSystemAttributeNames: []sqstypes.MessageSystemAttributeName{sqstypes.MessageSystemAttributeNameApproximateReceiveCount},
	})
	if err != nil {
		t.Fatalf("ApproximateReceiveCount: %v", err)
	}
	if len(out.Messages) == 0 {
		return 0
	}
	n := 0
	fmt.Sscanf(out.Messages[0].Attributes[string(sqstypes.MessageSystemAttributeNameApproximateReceiveCount)], "%d", &n)
	return n
}

func (ls *FlociSNSSQS) FilterPolicy(ctx context.Context, t *testing.T, topic string) string {
	t.Helper()
	topicOut, err := ls.SNSClient.CreateTopic(ctx, &sns.CreateTopicInput{Name: aws.String(topic)})
	if err != nil {
		t.Fatalf("FilterPolicy: CreateTopic %s: %v", topic, err)
	}
	subs, err := ls.SNSClient.ListSubscriptionsByTopic(ctx, &sns.ListSubscriptionsByTopicInput{TopicArn: topicOut.TopicArn})
	if err != nil || len(subs.Subscriptions) != 1 {
		t.Fatalf("FilterPolicy: ListSubscriptionsByTopic %s: %v (%d subscriptions)", topic, err, len(subs.Subscriptions))
	}
	attrs, err := ls.SNSClient.GetSubscriptionAttributes(ctx, &sns.GetSubscriptionAttributesInput{SubscriptionArn: subs.Subscriptions[0].SubscriptionArn})
	if err != nil {
		t.Fatalf("FilterPolicy: GetSubscriptionAttributes %s: %v", topic, err)
	}
	return attrs.Attributes["FilterPolicy"]
}
