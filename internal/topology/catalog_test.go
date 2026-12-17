package topology

import (
	"path"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExecutionEventCatalogIsRoutedInFull(t *testing.T) {
	example, err := Load("../../config/topology.example.yaml")
	require.NoError(t, err)

	gateway := []string{"workflow-stream-gateway"}
	want := map[string][]string{
		"WorkflowTaskCreated":         {"workflow-stream-gateway", "execution"},
		"WorkflowTaskClaimed":         gateway,
		"WorkflowTaskCompleted":       gateway,
		"WorkflowTaskDeferred":        gateway,
		"WorkflowTaskReassigned":      gateway,
		"WorkflowTaskSuperseded":      gateway,
		"WorkflowTaskFailed":          gateway,
		"WorkflowTaskSlaWarning":      gateway,
		"WorkflowTaskSlaBreached":     gateway,
		"WorkflowInstancePaused":      gateway,
		"WorkflowInstanceResumed":     gateway,
		"WorkflowInstanceCancelled":   gateway,
		"WorkflowInstanceTerminated":  gateway,
		"WorkflowInstanceDegraded":    gateway,
		"WorkflowInstanceFailed":      gateway,
		"WorkflowInstanceFinished":    gateway,
		"WorkflowInstanceStarted":     {},
		"WorkflowInstanceForceRouted": {},
	}
	for eventType, targets := range want {
		got, ok := example.Routes[eventType]
		assert.True(t, ok, "%s has an explicit route", eventType)
		if targets == nil {
			targets = []string{}
		}
		if got == nil {
			got = []string{}
		}
		assert.Equal(t, targets, got, "targets of %s", eventType)
	}
}

func TestNotificationEventsAreRoutedToTheGatewayFromTheirOwnQueue(t *testing.T) {
	example, err := Load("../../config/topology.example.yaml")
	require.NoError(t, err)

	assert.Equal(t, []string{"workflow-stream-gateway"}, example.Routes["NotificationCreated"])
	assert.Equal(t, []string{"workflow-stream-gateway"}, example.Routes["NotificationRead"])
	_, delivered := example.Routes["NotificationDeliveryFailed"]
	assert.False(t, delivered, "NotificationDeliveryFailed is not in the queue's filter and has no route")

	var urls []string
	for _, q := range example.Queues {
		if q.Name == "notification" {
			urls = append(urls, q.URL)
		}
	}
	require.Len(t, urls, 1)
	assert.Equal(t, "notification-workflow-q", path.Base(urls[0]))
}

func TestTenderEventsAreRoutedToTheGatewayFromTheirOwnQueue(t *testing.T) {
	example, err := Load("../../config/topology.example.yaml")
	require.NoError(t, err)

	for _, eventType := range []string{
		"TenderDocumentIndexed", "TenderDocumentQuarantined", "TenderKeyInformationExtracted", "TenderKeyInformationReExtracted", "TenderSectionSubmitted",
		"TenderSectionReviewed", "TenderSectionReturned", "TenderSectionSourceRemoved", "TenderSubmissionIssued", "TenderSubmissionResponseReceived",
	} {
		assert.Equal(t, []string{"workflow-stream-gateway"}, example.Routes[eventType], eventType)
	}

	var urls []string
	for _, q := range example.Queues {
		if q.Name == "tender" {
			urls = append(urls, q.URL)
		}
	}
	require.Len(t, urls, 1)
	assert.Equal(t, "tender-gateway-q", path.Base(urls[0]))
}
