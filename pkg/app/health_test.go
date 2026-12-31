package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/indiefan/home_assistant_nanit/pkg/baby"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHealthCheck(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	fresh := now.Add(-10 * time.Second)

	cases := map[string]struct {
		status  HealthStatus
		healthy bool
	}{
		"connected to every camera": {HealthStatus{Time: fresh, Ready: true, Cameras: 2, Connected: 2, LastConnected: fresh}, true},
		"one camera is off":         {HealthStatus{Time: fresh, Ready: true, Cameras: 2, Connected: 1, LastConnected: fresh}, true},
		"no camera for a moment":    {HealthStatus{Time: fresh, Ready: true, Cameras: 2, Connected: 0, LastConnected: now.Add(-2 * time.Minute)}, true},
		"no camera for long":        {HealthStatus{Time: fresh, Ready: true, Cameras: 2, Connected: 0, LastConnected: now.Add(-11 * time.Minute)}, false},
		"an account without camera": {HealthStatus{Time: fresh, Ready: true, Cameras: 0, Connected: 0, LastConnected: now.Add(-time.Hour)}, true},
		"starting":                  {HealthStatus{Time: fresh, Ready: false, LastConnected: now.Add(-time.Minute)}, true},
		"a start that does not end": {HealthStatus{Time: fresh, Ready: false, LastConnected: now.Add(-11 * time.Minute)}, false},
		"a program that hangs":      {HealthStatus{Time: now.Add(-2 * time.Minute), Ready: true, Cameras: 2, Connected: 2, LastConnected: now.Add(-2 * time.Minute)}, false},
	}

	for name, c := range cases {
		healthy, reason := c.status.Check(now)
		assert.Equal(t, c.healthy, healthy, "%v: %v", name, reason)
		assert.NotEmpty(t, reason, name)
	}
}

func TestHealthReporterCountsTheConnectedCameras(t *testing.T) {
	states := baby.NewStateManager()
	reporter := newHealthReporter(filepath.Join(t.TempDir(), "health.json"), states)
	start := reporter.started

	status := reporter.status(true, []string{"a", "b"}, start.Add(time.Minute))
	assert.Equal(t, 2, status.Cameras)
	assert.Equal(t, 0, status.Connected)
	assert.Equal(t, start, status.LastConnected)

	states.Update("a", *baby.NewState().SetWebsocketAlive(true))

	status = reporter.status(true, []string{"a", "b"}, start.Add(2*time.Minute))
	assert.Equal(t, 1, status.Connected)
	assert.Equal(t, start.Add(2*time.Minute), status.LastConnected)

	states.Update("a", *baby.NewState().SetWebsocketAlive(false))

	status = reporter.status(true, []string{"a", "b"}, start.Add(3*time.Minute))
	assert.Equal(t, 0, status.Connected)
	assert.Equal(t, start.Add(2*time.Minute), status.LastConnected)
}

func TestHealthFileIsWrittenAndRead(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "health.json")
	written := HealthStatus{Time: time.Now().Round(time.Second), Ready: true, Cameras: 2, Connected: 1, LastConnected: time.Now().Round(time.Second)}

	require.NoError(t, writeHealthStatus(filename, written))

	read, err := ReadHealthStatus(filename)
	require.NoError(t, err)
	assert.True(t, written.Time.Equal(read.Time))
	assert.Equal(t, 1, read.Connected)

	_, err = ReadHealthStatus(filepath.Join(t.TempDir(), "none.json"))
	assert.Error(t, err)
}
