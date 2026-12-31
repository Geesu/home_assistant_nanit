package rtmpserver

import (
	"testing"
	"time"

	"github.com/indiefan/home_assistant_nanit/pkg/baby"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newDemandHandler(startWait time.Duration) *rtmpHandler {
	handler := newRtmpHandler(baby.NewStateManager())
	handler.demand = baby.NewDemand(time.Hour)
	handler.startWait = startWait

	return handler
}

// Without streams on demand, a viewer that finds no stream is turned
// away at once, as before.
func TestViewerWithoutAStreamIsTurnedAwayAtOnce(t *testing.T) {
	handler := newRtmpHandler(baby.NewStateManager())

	started := time.Now()
	subscriber, _ := handler.awaitSubscriber("baby-1", make(chan bool))

	assert.Nil(t, subscriber)
	assert.True(t, time.Since(started) < time.Second)
}

// With streams on demand, the viewer waits until its stream arrives.
func TestViewerWaitsForAStreamOnDemand(t *testing.T) {
	handler := newDemandHandler(5 * time.Second)

	go func() {
		time.Sleep(250 * time.Millisecond)
		handler.getNewPublisher("baby-1", &fakeConn{})
	}()

	subscriber, unsubscribe := handler.awaitSubscriber("baby-1", make(chan bool))

	require.NotNil(t, subscriber)
	unsubscribe()
}

func TestViewerGivesUpWhenNoStreamArrives(t *testing.T) {
	handler := newDemandHandler(300 * time.Millisecond)

	started := time.Now()
	subscriber, _ := handler.awaitSubscriber("baby-1", make(chan bool))

	assert.Nil(t, subscriber)
	assert.True(t, time.Since(started) >= 300*time.Millisecond)
}

func TestWaitEndsWhenTheViewerIsGone(t *testing.T) {
	handler := newDemandHandler(time.Minute)

	gone := make(chan bool)
	close(gone)

	started := time.Now()
	subscriber, _ := handler.awaitSubscriber("baby-1", gone)

	assert.Nil(t, subscriber)
	assert.True(t, time.Since(started) < 5*time.Second)
}
