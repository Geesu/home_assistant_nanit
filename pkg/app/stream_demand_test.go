package app

import (
	"testing"
	"time"

	"github.com/indiefan/home_assistant_nanit/pkg/baby"
)

// startKeeperOnDemand runs a keeper whose stream runs on demand only.
func startKeeperOnDemand(t *testing.T, camera *fakeCamera, idle time.Duration) (*keeperTest, *baby.Demand) {
	demand := baby.NewDemand(idle)

	test := startKeeper(t, camera, func(_ *baby.StateManager, keeper *streamKeeper) {
		keeper.demand = demand
	})

	return test, demand
}

// Without a viewer the keeper asks for no stream. It asks the camera once
// to stop one that an earlier run of the program may have left.
func TestKeeperOnDemandDoesNotAskWithoutAViewer(t *testing.T) {
	camera := newFakeCamera(nil)
	camera.streamArrives = true

	startKeeperOnDemand(t, camera, time.Hour)

	camera.expect(t, stopped)
	camera.expectNoRequest(t)
}

// The first viewer gets the stream asked for at once, and the stream is
// stopped a while after the last viewer has left.
func TestKeeperOnDemandAsksForAViewerAndStopsAfterTheLast(t *testing.T) {
	camera := newFakeCamera(nil)
	camera.streamArrives = true

	test, demand := startKeeperOnDemand(t, camera, 30*time.Millisecond)

	camera.expect(t, stopped)
	camera.expectNoRequest(t)

	leave := demand.Enter(testBabyUID)

	camera.expect(t, stopped, started)
	camera.expectNoRequest(t)

	leave()

	// The camera ends its stream when it is told to stop
	camera.expect(t, stopped)
	test.setStream(baby.StreamState_Unhealthy)

	camera.expectNoRequest(t)

	// And again for the next viewer
	demand.Enter(testBabyUID)
	camera.expect(t, stopped, started)
}

// A viewer of another camera wakes nothing.
func TestKeeperOnDemandIgnoresAViewerOfAnotherCamera(t *testing.T) {
	camera := newFakeCamera(nil)
	camera.streamArrives = true

	_, demand := startKeeperOnDemand(t, camera, time.Hour)

	camera.expect(t, stopped)

	demand.Enter("another-baby")
	camera.expectNoRequest(t)
}

// While a viewer waits, the keeper asks again after a refusal, as it does
// for a stream that runs all the time.
func TestKeeperOnDemandAsksAgainAfterARefusal(t *testing.T) {
	camera := newFakeCamera(errLimit, nil)
	camera.streamArrives = true

	_, demand := startKeeperOnDemand(t, camera, time.Hour)

	camera.expect(t, stopped)

	demand.Enter(testBabyUID)

	camera.expect(t, stopped, started, stopped, started)
	camera.expectNoRequest(t)
}

// A stream that goes on after the camera was told to stop is told again.
func TestKeeperOnDemandStopsAgainWhenTheStreamGoesOn(t *testing.T) {
	camera := newFakeCamera(nil)

	startKeeper(t, camera, func(states *baby.StateManager, keeper *streamKeeper) {
		keeper.demand = baby.NewDemand(time.Hour)
		states.Update(testBabyUID, *baby.NewState().SetStreamState(baby.StreamState_Alive))
	})

	camera.expect(t, stopped, stopped)
}

// At a stop of the program an idle keeper has nothing left to stop.
func TestKeeperOnDemandSendsNothingAtAStopWhenIdle(t *testing.T) {
	camera := newFakeCamera(nil)

	test, _ := startKeeperOnDemand(t, camera, time.Hour)

	camera.expect(t, stopped)
	camera.expectNoRequest(t)

	test.stop(t)
	camera.expectNoRequest(t)
}
