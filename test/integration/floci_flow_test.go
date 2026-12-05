//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-events/v2/pkg/events"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/workflow-events-consumer/internal/consumer"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/workflow-events-consumer/internal/forwarder"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/workflow-events-consumer/internal/topology"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/workflow-events-consumer/test/fixtures"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/workflow-events-consumer/test/mocks"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/workflow-events-consumer/test/obstest"
)

// events.NewSQSConsumer resolves credentials via the AWS SDK's default chain
// — it has no static-credentials injection point of its own — so Floci
// runs need these set for the SDK to sign requests at all.
func setFlociCredentials(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", "test")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test")
	t.Setenv("AWS_REGION", "us-east-1")
}

func exampleRoutes(t *testing.T) map[string][]string {
	t.Helper()
	topo, err := topology.Load("../../config/topology.example.yaml")
	require.NoError(t, err)
	return topo.Routes
}

func buildConsumer(t *testing.T, ls *fixtures.FlociSNSSQS, queueName, queueURL string, fwd *forwarder.Forwarder, visibilityTimeout time.Duration) events.Consumer {
	t.Helper()
	router := consumer.NewRouter(exampleRoutes(t), fwd.Names())
	deadLetters, err := events.NewSQSDLQPublisher(events.DLQConfig{Region: "us-east-1", EndpointURL: ls.EndpointURL, ConsumerName: "test"})
	require.NoError(t, err)
	c, err := consumer.Build(
		consumer.QueueSpec{Name: queueName, URL: queueURL},
		consumer.Options{
			DeadLetters:        deadLetters,
			Region:             "us-east-1",
			EndpointURL:        ls.EndpointURL,
			Concurrency:        2,
			VisibilityTimeout:  visibilityTimeout,
			DrainTimeout:       5 * time.Second,
			HandlerTimeout:     visibilityTimeout,
			RetryBackoffBase:   time.Second,
			RetryBackoffMax:    5 * time.Second,
			QueueDepthInterval: 10 * time.Second,
			MaxReceiveCount:    consumer.DefaultMaxReceiveCount,
		},
		fwd,
		router,
	)
	require.NoError(t, err)
	return c
}

func startConsumer(t *testing.T, c events.Consumer) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = c.Start(ctx) }()
	t.Cleanup(func() {
		cancel()
		_ = c.Stop()
	})
}

func TestFlociFlow_RoutesToOnlyExecution(t *testing.T) {
	obstest.Setup()
	setFlociCredentials(t)
	ctx := context.Background()
	ls := fixtures.NewFlociSNSSQS(ctx, t)

	exec := mocks.NewDownstream()
	defer exec.Close()
	def := mocks.NewDownstream()
	defer def.Close()

	fwd := forwarder.New(
		forwarder.NewTarget("execution", exec.URL(), "", 5*time.Second),
		forwarder.NewTarget("definition", def.URL(), "", 5*time.Second),
	)

	membershipQueue := ls.Queues["iam-membership-events"]
	startConsumer(t, buildConsumer(t, ls, "membership", membershipQueue.QueueURL, fwd, 5*time.Second))

	// DelegationStarted is execution-only per config/topology.example.yaml/testRoutes —
	// definition_service should never see it.
	env := events.NewEnvelope("DelegationStarted", "iam", json.RawMessage(`{"delegate_user_id":"u-1"}`))
	body, err := json.Marshal(env)
	require.NoError(t, err)
	ls.SendToQueue(ctx, t, "iam-membership-events", body)

	require.Eventually(t, func() bool {
		return exec.Count() == 1
	}, 15*time.Second, 200*time.Millisecond, "execution should receive the event")

	require.Eventually(t, func() bool {
		return len(ls.DrainQueue(ctx, t, membershipQueue.QueueURL)) == 0
	}, 15*time.Second, 200*time.Millisecond, "message should be acked once execution succeeds")

	assert.Equal(t, 0, def.Count(), "definition should never receive an execution-only event")
	assert.Equal(t, "iam-system", exec.LastHeaders().Get("x-tenant-roles"))
	assert.GreaterOrEqual(t, obstest.Sum(t, "platform_messages_processed_total", map[string]string{"event_type": "DelegationStarted"}), 1.0,
		"the platform-events consumer records the processed message")
	assert.GreaterOrEqual(t, obstest.Sum(t, "workflow_events_consumer_forward_total", map[string]string{"target": "execution", "result": "ok"}), 1.0)
}

func TestFlociFlow_RoutesToOnlyDefinition(t *testing.T) {
	obstest.Setup()
	setFlociCredentials(t)
	ctx := context.Background()
	ls := fixtures.NewFlociSNSSQS(ctx, t)

	exec := mocks.NewDownstream()
	defer exec.Close()
	def := mocks.NewDownstream()
	defer def.Close()

	fwd := forwarder.New(
		forwarder.NewTarget("execution", exec.URL(), "", 5*time.Second),
		forwarder.NewTarget("definition", def.URL(), "", 5*time.Second),
	)

	membershipQueue := ls.Queues["iam-membership-events"]
	startConsumer(t, buildConsumer(t, ls, "membership", membershipQueue.QueueURL, fwd, 5*time.Second))

	// DepartmentMembershipRevoked is definition-only per config/topology.example.yaml/testRoutes.
	env := events.NewEnvelope("DepartmentMembershipRevoked", "iam", json.RawMessage(`{"department_id":"d-1"}`))
	body, err := json.Marshal(env)
	require.NoError(t, err)
	ls.Publish(ctx, t, "iam-membership-events", body)

	require.Eventually(t, func() bool {
		return def.Count() == 1
	}, 15*time.Second, 200*time.Millisecond, "definition should receive the event")

	require.Eventually(t, func() bool {
		return len(ls.DrainQueue(ctx, t, membershipQueue.QueueURL)) == 0
	}, 15*time.Second, 200*time.Millisecond, "message should be acked once definition succeeds")

	assert.Equal(t, 0, exec.Count(), "execution should never receive a definition-only event")
	assert.Equal(t, "iam-system", def.LastHeaders().Get("x-tenant-roles"))
}

func TestFlociFlow_UnknownTypeBroadcastsToEveryTargetThatAcceptsIt(t *testing.T) {
	obstest.Setup()
	setFlociCredentials(t)
	ctx := context.Background()
	ls := fixtures.NewFlociSNSSQS(ctx, t)

	exec := mocks.NewDownstream()
	defer exec.Close()
	def := mocks.NewDownstream()
	defer def.Close()

	fwd := forwarder.New(
		forwarder.NewTarget("execution", exec.URL(), "", 5*time.Second),
		forwarder.NewTarget("definition", def.URL(), "", 5*time.Second),
	)

	membershipQueue := ls.Queues["iam-membership-events"]
	startConsumer(t, buildConsumer(t, ls, "membership", membershipQueue.QueueURL, fwd, 5*time.Second))

	env := events.NewEnvelope("SomeFutureEventType", "iam", json.RawMessage(`{}`))
	body, err := json.Marshal(env)
	require.NoError(t, err)
	ls.SendToQueue(ctx, t, "iam-membership-events", body)

	require.Eventually(t, func() bool {
		return def.Count() == 1
	}, 15*time.Second, 200*time.Millisecond, "an unrecognized type should reach every target that accepts it")
	assert.Equal(t, 0, exec.Count(), "execution has no route for an uncategorised type")
}

func TestFlociFlow_OneTargetFailsBlocksAck(t *testing.T) {
	obstest.Setup()
	setFlociCredentials(t)
	ctx := context.Background()
	ls := fixtures.NewFlociSNSSQS(ctx, t)

	exec := mocks.NewDownstream()
	defer exec.Close()
	def := mocks.NewDownstream()
	defer def.Close()
	// UserDeleted is execution-only (testRoutes) — failing execution itself
	// is the only way to exercise "redeliver until the resolved target succeeds".
	exec.SetStatus(http.StatusInternalServerError)

	fwd := forwarder.New(
		forwarder.NewTarget("execution", exec.URL(), "", 5*time.Second),
		forwarder.NewTarget("definition", def.URL(), "", 5*time.Second),
	)

	userQueue := ls.Queues["iam-user-events"]
	startConsumer(t, buildConsumer(t, ls, "user", userQueue.QueueURL, fwd, 2*time.Second))

	env := events.NewEnvelope("UserDeleted", "iam", json.RawMessage(`{"user_id":"u-2"}`))
	body, err := json.Marshal(env)
	require.NoError(t, err)
	ls.Publish(ctx, t, "iam-user-events", body)

	require.Eventually(t, func() bool {
		return exec.Count() >= 2
	}, 15*time.Second, 200*time.Millisecond, "message should redeliver while execution keeps failing")

	exec.SetStatus(http.StatusOK)

	require.Eventually(t, func() bool {
		return len(ls.DrainQueue(ctx, t, userQueue.QueueURL)) == 0
	}, 15*time.Second, 200*time.Millisecond, "message should clear once execution succeeds")
}

func TestFlociFlow_PermanentFailureReachesTheDLQAfterOneDelivery(t *testing.T) {
	obstest.Setup()
	setFlociCredentials(t)
	ctx := context.Background()
	ls := fixtures.NewFlociSNSSQS(ctx, t)

	exec := mocks.NewDownstream()
	defer exec.Close()
	exec.SetStatus(http.StatusBadRequest)

	fwd := forwarder.New(forwarder.NewTarget("execution", exec.URL(), "", 5*time.Second))

	userQueue := ls.Queues["iam-user-events"]
	startConsumer(t, buildConsumer(t, ls, "user", userQueue.QueueURL, fwd, 2*time.Second))

	env := events.NewEnvelope("UserDeleted", "iam", json.RawMessage(`{"user_id":"u-3"}`))
	body, err := json.Marshal(env)
	require.NoError(t, err)
	ls.Publish(ctx, t, "iam-user-events", body)

	var dead []string
	require.Eventually(t, func() bool {
		dead = append(dead, ls.DrainQueue(ctx, t, userQueue.DLQURL)...)
		return len(dead) == 1
	}, 15*time.Second, 200*time.Millisecond, "the message should be on the DLQ")

	assert.JSONEq(t, string(body), dead[0], "the original message is forwarded")
	assert.Equal(t, 1, exec.Count(), "a permanent failure is delivered once, not retried")
	assert.Equal(t, 0, len(ls.DrainQueue(ctx, t, userQueue.QueueURL)), "the source message is deleted")
}

func TestFlociFlow_TransientFailureIsNotDeadLettered(t *testing.T) {
	obstest.Setup()
	setFlociCredentials(t)
	ctx := context.Background()
	ls := fixtures.NewFlociSNSSQS(ctx, t)

	exec := mocks.NewDownstream()
	defer exec.Close()
	exec.SetStatus(http.StatusServiceUnavailable)

	fwd := forwarder.New(forwarder.NewTarget("execution", exec.URL(), "", 5*time.Second))

	userQueue := ls.Queues["iam-user-events"]
	startConsumer(t, buildConsumer(t, ls, "user", userQueue.QueueURL, fwd, 2*time.Second))

	env := events.NewEnvelope("UserDeleted", "iam", json.RawMessage(`{"user_id":"u-4"}`))
	body, err := json.Marshal(env)
	require.NoError(t, err)
	ls.Publish(ctx, t, "iam-user-events", body)

	require.Eventually(t, func() bool { return exec.Count() >= 2 }, 20*time.Second, 200*time.Millisecond, "a 503 is redelivered")
	assert.Empty(t, ls.DrainQueue(ctx, t, userQueue.DLQURL), "a transient failure stays on the source queue")
}

func TestFlociFlow_SchemaEncodedEventIsForwardedUnchanged(t *testing.T) {
	obstest.Setup()
	setFlociCredentials(t)
	ctx := context.Background()
	ls := fixtures.NewFlociSNSSQS(ctx, t)

	exec := mocks.NewDownstream()
	defer exec.Close()
	fwd := forwarder.New(forwarder.NewTarget("execution", exec.URL(), "", 5*time.Second))

	membershipQueue := ls.Queues["iam-membership-events"]
	startConsumer(t, buildConsumer(t, ls, "membership", membershipQueue.QueueURL, fwd, 5*time.Second))

	env := events.NewEnvelope("DelegationStarted", "iam", json.RawMessage(`"AAEC"`))
	env.SchemaID = "schema-1"
	body, err := json.Marshal(env)
	require.NoError(t, err)
	ls.SendToQueue(ctx, t, "iam-membership-events", body)

	require.Eventually(t, func() bool { return exec.Count() == 1 }, 15*time.Second, 200*time.Millisecond)
	got := exec.Received()[0]
	assert.Equal(t, "schema-1", got.SchemaID)
	assert.JSONEq(t, `"AAEC"`, string(got.Payload))
}

type capturingLogger struct {
	mu    sync.Mutex
	lines []string
}

func (l *capturingLogger) record(msg string, fields map[string]interface{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprint(msg, fields))
}
func (l *capturingLogger) Debug(msg string, f map[string]interface{}) { l.record(msg, f) }
func (l *capturingLogger) Info(msg string, f map[string]interface{})  { l.record(msg, f) }
func (l *capturingLogger) Warn(msg string, f map[string]interface{})  { l.record(msg, f) }
func (l *capturingLogger) Error(msg string, f map[string]interface{}) { l.record(msg, f) }

func (l *capturingLogger) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

func TestFlociFlow_MalformedBodyIsDeadLetteredAndNeverLogged(t *testing.T) {
	obstest.Setup()
	setFlociCredentials(t)
	ctx := context.Background()
	ls := fixtures.NewFlociSNSSQS(ctx, t)

	deadLetters, err := events.NewSQSDLQPublisher(events.DLQConfig{Region: "us-east-1", EndpointURL: ls.EndpointURL, ConsumerName: "test"})
	require.NoError(t, err)
	logs := &capturingLogger{}
	userQueue := ls.Queues["iam-user-events"]
	c, err := consumer.Build(
		consumer.QueueSpec{Name: "user", URL: userQueue.QueueURL},
		consumer.Options{DeadLetters: deadLetters, Region: "us-east-1", EndpointURL: ls.EndpointURL, Concurrency: 1, VisibilityTimeout: 5 * time.Second, DrainTimeout: 5 * time.Second, MaxReceiveCount: consumer.DefaultMaxReceiveCount, Logger: logs},
		forwarder.New(),
		consumer.NewRouter(exampleRoutes(t), nil),
	)
	require.NoError(t, err)
	startConsumer(t, c)

	ls.SendToQueue(ctx, t, "iam-user-events", []byte("not-json tenant-secret-4711"))

	var dead []string
	require.Eventually(t, func() bool {
		dead = append(dead, ls.DrainQueue(ctx, t, userQueue.DLQURL)...)
		return len(dead) == 1
	}, 15*time.Second, 200*time.Millisecond, "the malformed message should reach the DLQ")

	assert.NotContains(t, logs.text(), "tenant-secret-4711", "message bodies carry tenant data and stay out of the logs")
}

func TestFlociFlow_TheSubscriptionFilterNamesTheQueuesEventsAndLetsThemThrough(t *testing.T) {
	setFlociCredentials(t)
	ctx := context.Background()
	ls := fixtures.NewFlociSNSSQS(ctx, t)
	queue := ls.Queues["iam-membership-events"]

	policy := ls.FilterPolicy(ctx, t, "iam-membership-events")
	var filter map[string][]string
	require.NoError(t, json.Unmarshal([]byte(policy), &filter))
	assert.Contains(t, filter["EventType"], "MembershipRevoked")
	assert.NotContains(t, filter["EventType"], "TenantSeatOverageDetected", "an event outside the queue's list is filtered out by the subscription")

	inside, err := json.Marshal(events.NewEnvelope("MembershipRevoked", "iam", json.RawMessage(`{}`)))
	require.NoError(t, err)
	ls.Publish(ctx, t, "iam-membership-events", inside)

	var bodies []string
	require.Eventually(t, func() bool {
		bodies = append(bodies, ls.DrainQueue(ctx, t, queue.QueueURL)...)
		return len(bodies) >= 1
	}, 15*time.Second, 200*time.Millisecond)
	require.Len(t, bodies, 1)
	assert.Contains(t, bodies[0], "MembershipRevoked")
}

func TestFlociFlow_NotificationEventsReachOnlyTheStreamGatewayFromTheirOwnQueue(t *testing.T) {
	obstest.Setup()
	setFlociCredentials(t)
	ctx := context.Background()
	ls := fixtures.NewFlociSNSSQS(ctx, t)

	exec := mocks.NewDownstream()
	defer exec.Close()
	gateway := mocks.NewDownstream()
	defer gateway.Close()
	fwd := forwarder.New(
		forwarder.NewTarget("execution", exec.URL(), "", 5*time.Second),
		forwarder.NewTarget("workflow-stream-gateway", gateway.URL(), "", 5*time.Second),
	)
	queue := ls.Queues["notification-events"]
	startConsumer(t, buildConsumer(t, ls, "notification", queue.QueueURL, fwd, 5*time.Second))

	for _, eventType := range []string{"NotificationCreated", "NotificationRead"} {
		env := events.NewEnvelope(eventType, "notification-svc", json.RawMessage(`{"user_id":"00000000-0000-4000-8000-0000000000a1"}`))
		body, err := json.Marshal(env)
		require.NoError(t, err)
		ls.Publish(ctx, t, "notification-events", body)
	}

	require.Eventually(t, func() bool { return gateway.Count() == 2 }, 15*time.Second, 200*time.Millisecond, "the gateway receives both events")
	require.Eventually(t, func() bool {
		return len(ls.DrainQueue(ctx, t, queue.QueueURL)) == 0
	}, 15*time.Second, 200*time.Millisecond, "both messages are acked once the gateway succeeds")

	var got []string
	for _, e := range gateway.Received() {
		got = append(got, e.Type)
		assert.Equal(t, "notification-svc", e.Source)
	}
	assert.ElementsMatch(t, []string{"NotificationCreated", "NotificationRead"}, got)
	assert.Equal(t, 0, exec.Count(), "execution is not a target of Notification events")
	assert.Empty(t, ls.DrainQueue(ctx, t, queue.DLQURL))
}

func TestFlociFlow_NotificationQueueFilterLetsTheTwoEventsThroughAndKeepsDeliveryFailedOut(t *testing.T) {
	setFlociCredentials(t)
	ctx := context.Background()
	ls := fixtures.NewFlociSNSSQS(ctx, t)
	queue := ls.Queues["notification-events"]

	var filter map[string][]string
	require.NoError(t, json.Unmarshal([]byte(ls.FilterPolicy(ctx, t, "notification-events")), &filter))
	assert.ElementsMatch(t, []string{"NotificationCreated", "NotificationRead"}, filter["EventType"])

	for _, eventType := range []string{"NotificationDeliveryFailed", "NotificationCreated"} {
		body, err := json.Marshal(events.NewEnvelope(eventType, "notification-svc", json.RawMessage(`{}`)))
		require.NoError(t, err)
		ls.Publish(ctx, t, "notification-events", body)
	}

	var bodies []string
	require.Eventually(t, func() bool {
		bodies = append(bodies, ls.DrainQueue(ctx, t, queue.QueueURL)...)
		return len(bodies) >= 1
	}, 15*time.Second, 200*time.Millisecond)
	time.Sleep(time.Second)
	bodies = append(bodies, ls.DrainQueue(ctx, t, queue.QueueURL)...)
	require.Len(t, bodies, 1, "only the event inside the filter arrives")
	assert.Contains(t, bodies[0], "NotificationCreated")
}

func TestFlociFixtureMatchesTheLocalStackScript(t *testing.T) {
	script, err := os.ReadFile("../../scripts/init-floci.sh")
	require.NoError(t, err)
	calls := strings.Split(string(script), "\ncreate_topology ")[1:]
	for _, topo := range fixtures.Topologies {
		var call string
		for _, c := range calls {
			if strings.HasPrefix(c, topo.Topic+" "+topo.Queue+" "+topo.DLQ) {
				call = c
			}
		}
		require.NotEmpty(t, call, "init-floci.sh provisions %s", topo.Queue)
		for _, e := range topo.Events {
			assert.Contains(t, call, `"`+e+`"`, "init-floci.sh filters %s into %s", e, topo.Queue)
		}
	}
}
