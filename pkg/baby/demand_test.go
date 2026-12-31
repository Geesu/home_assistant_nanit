package baby

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func awaitChange(t *testing.T, changes <-chan string) string {
	select {
	case babyUID := <-changes:
		return babyUID
	case <-time.After(5 * time.Second):
		t.Fatal("the demand did not change")
		panic("unreachable")
	}
}

func watch(demand *Demand) <-chan string {
	changes := make(chan string, 16)
	demand.Subscribe(func(babyUID string) { changes <- babyUID })
	return changes
}

func TestDemandLastsUntilAWhileAfterTheLastViewer(t *testing.T) {
	demand := NewDemand(40 * time.Millisecond)
	changes := watch(demand)

	assert.False(t, demand.Wanted("a"))

	leaveFirst := demand.Enter("a")
	require.Equal(t, "a", awaitChange(t, changes))
	assert.True(t, demand.Wanted("a"))
	assert.False(t, demand.Wanted("b"))

	leaveSecond := demand.Enter("a")
	leaveFirst()
	leaveFirst()

	time.Sleep(80 * time.Millisecond)
	assert.True(t, demand.Wanted("a"), "one viewer is still there")

	leaveSecond()
	assert.True(t, demand.Wanted("a"), "the stream stays wanted for a while")

	require.Equal(t, "a", awaitChange(t, changes))
	assert.False(t, demand.Wanted("a"))
}

func TestDemandGoesOnWhenAViewerComesBackInTime(t *testing.T) {
	demand := NewDemand(60 * time.Millisecond)
	changes := watch(demand)

	leave := demand.Enter("a")
	awaitChange(t, changes)
	leave()

	time.Sleep(20 * time.Millisecond)
	leave = demand.Enter("a")

	time.Sleep(100 * time.Millisecond)
	assert.True(t, demand.Wanted("a"))

	select {
	case <-changes:
		t.Fatal("the demand changed although a viewer came back in time")
	default:
	}

	leave()
	awaitChange(t, changes)
	assert.False(t, demand.Wanted("a"))
}
