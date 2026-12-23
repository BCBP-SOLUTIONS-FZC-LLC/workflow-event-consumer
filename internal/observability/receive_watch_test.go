package observability_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	awssqs "github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-events/v2/pkg/events"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/gincommon"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/workflow-events-consumer/internal/observability"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/workflow-events-consumer/test/obstest"
)

func TestReceiveWatch_HealthyWhileReceivesSucceed(t *testing.T) {
	now := time.Unix(1000, 0)
	g := &obstest.ReceiveGatherer{Successes: 10}
	w := observability.NewReceiveWatch(g, 2*time.Minute, func() time.Time { return now })

	now = now.Add(90 * time.Second)
	g.Successes = 15
	assert.True(t, w.Healthy())

	now = now.Add(90 * time.Second)
	g.Successes = 20
	assert.True(t, w.Healthy(), "progress resets the window")
}

func TestReceiveWatch_UnhealthyWhenNoReceiveSucceedsWithinTheWindow(t *testing.T) {
	now := time.Unix(1000, 0)
	g := &obstest.ReceiveGatherer{Successes: 10}
	w := observability.NewReceiveWatch(g, 2*time.Minute, func() time.Time { return now })

	now = now.Add(time.Minute)
	assert.True(t, w.Healthy(), "inside the window after start")

	now = now.Add(2 * time.Minute)
	assert.False(t, w.Healthy(), "errors and deletes do not count as receiving")
}

func TestReceiveWatch_UnhealthyWhenTheSeriesNeverAppears(t *testing.T) {
	now := time.Unix(1000, 0)
	w := observability.NewReceiveWatch(prometheus.NewRegistry(), time.Minute, func() time.Time { return now })

	now = now.Add(2 * time.Minute)

	assert.False(t, w.Healthy())
}

func TestReceiveWatch_UnhealthyUntilTheFirstReceiveSucceeds(t *testing.T) {
	now := time.Unix(1000, 0)
	g := &obstest.ReceiveGatherer{Successes: 0}
	w := observability.NewReceiveWatch(g, 2*time.Minute, func() time.Time { return now })

	assert.False(t, w.Healthy(), "a pod whose first receive has not succeeded is not ready, so a bad rollout never replaces a healthy pod")

	g.Successes = 1
	assert.True(t, w.Healthy())
}

type oneEmptyReceive struct {
	calls      atomic.Int32
	secondCall chan struct{}
}

func (c *oneEmptyReceive) ReceiveMessage(ctx context.Context, _ *awssqs.ReceiveMessageInput, _ ...func(*awssqs.Options)) (*awssqs.ReceiveMessageOutput, error) {
	switch c.calls.Add(1) {
	case 1:
		return &awssqs.ReceiveMessageOutput{}, nil
	case 2:
		close(c.secondCall)
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func (*oneEmptyReceive) DeleteMessage(context.Context, *awssqs.DeleteMessageInput, ...func(*awssqs.Options)) (*awssqs.DeleteMessageOutput, error) {
	return &awssqs.DeleteMessageOutput{}, nil
}

func (*oneEmptyReceive) ChangeMessageVisibility(context.Context, *awssqs.ChangeMessageVisibilityInput, ...func(*awssqs.Options)) (*awssqs.ChangeMessageVisibilityOutput, error) {
	return &awssqs.ChangeMessageVisibilityOutput{}, nil
}

func TestReceiveWatch_ReadsTheSeriesTheSqsConsumerRecords(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "none")
	obstest.Init(t)
	now := time.Unix(1000, 0)
	w := observability.NewReceiveWatch(gincommon.MetricsGatherer(), time.Minute, func() time.Time { return now })
	now = now.Add(2 * time.Minute)
	require.False(t, w.Healthy())

	client := &oneEmptyReceive{secondCall: make(chan struct{})}
	c, err := events.NewSQSConsumerWithClient(
		events.SQSConfig{QueueURL: "http://127.0.0.1:1/000000000000/receive-watch-q", Region: "eu-central-1"},
		client,
		func(context.Context, events.Envelope[json.RawMessage]) error { return nil },
	)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = c.Start(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("consumer did not stop")
		}
	})

	select {
	case <-client.secondCall:
	case <-time.After(10 * time.Second):
		t.Fatal("the consumer never polled a second time")
	}

	assert.True(t, w.Healthy(), "the watcher must find the successful receive under the library's name and labels")
}

type switchableGatherer struct {
	inner *obstest.ReceiveGatherer
	fail  bool
}

func (g *switchableGatherer) Gather() ([]*dto.MetricFamily, error) {
	if g.fail {
		return nil, errors.New("scrape failed")
	}
	return g.inner.Gather()
}

func TestReceiveWatch_AFailedScrapeNeitherInventsNorErasesASuccess(t *testing.T) {
	now := time.Unix(1000, 0)
	g := &switchableGatherer{inner: &obstest.ReceiveGatherer{Successes: 3}}
	w := observability.NewReceiveWatch(g, 2*time.Minute, func() time.Time { return now })

	g.fail = true
	now = now.Add(time.Minute)
	assert.True(t, w.Healthy(), "a scrape failure inside the window keeps the earlier success")

	now = now.Add(2 * time.Minute)
	assert.False(t, w.Healthy(), "a scrape failure never counts as a receive")
}

func TestReceiveWatch_AScrapeThatFailsAtStartIsNotHealthy(t *testing.T) {
	now := time.Unix(1000, 0)
	g := &switchableGatherer{inner: &obstest.ReceiveGatherer{Successes: 3}, fail: true}
	w := observability.NewReceiveWatch(g, time.Minute, func() time.Time { return now })

	assert.False(t, w.Healthy())
}

type otherSeriesGatherer struct{}

func (otherSeriesGatherer) Gather() ([]*dto.MetricFamily, error) {
	name := "platform_something_else"
	count := uint64(9)
	k, v := "outcome", "success"
	return []*dto.MetricFamily{{Name: &name, Type: dto.MetricType_HISTOGRAM.Enum(), Metric: []*dto.Metric{
		{Label: []*dto.LabelPair{{Name: &k, Value: &v}}, Histogram: &dto.Histogram{SampleCount: &count}},
	}}}, nil
}

func TestReceiveWatch_OnlyTheSqsReceiveSeriesCounts(t *testing.T) {
	now := time.Unix(1000, 0)
	w := observability.NewReceiveWatch(otherSeriesGatherer{}, time.Minute, func() time.Time { return now })

	assert.False(t, w.Healthy())
}
