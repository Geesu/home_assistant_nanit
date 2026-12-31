package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/indiefan/home_assistant_nanit/pkg/baby"
	"github.com/indiefan/home_assistant_nanit/pkg/utils"
	"github.com/rs/zerolog/log"
)

const (
	// DefaultHealthFile - where the program writes how it is doing
	DefaultHealthFile = "/tmp/nanit-health.json"

	// healthInterval - time between two writes of the health file
	healthInterval = 15 * time.Second

	// healthStaleAfter - a health file that is older than this comes
	// from a program that has stopped or hangs
	healthStaleAfter = 60 * time.Second

	// healthConnectGrace - the program may be without any connection to
	// a camera for this long. A start without network, a restart of the
	// router and an outage of the Nanit service all pass by themselves,
	// and the program tries again on its own all the while.
	healthConnectGrace = 10 * time.Minute
)

// HealthStatus - what the program writes about itself for the command
// "healthcheck", which is what a container runtime asks
type HealthStatus struct {
	// Time - when this was written
	Time time.Time `json:"time"`

	// Ready - the login has worked and the list of cameras is known
	Ready bool `json:"ready"`

	// Cameras - cameras that the program serves, and how many of them
	// it is connected to through the Nanit service right now
	Cameras   int `json:"cameras"`
	Connected int `json:"connected"`

	// LastConnected - the last time at least one camera was connected,
	// or the start of the program before the first time
	LastConnected time.Time `json:"lastConnected"`
}

// Check tells whether the status is that of a program that works, and
// says why in a line.
//
// One camera that is switched off does not count against the program,
// and neither does a stream that is not running: both are outside of it.
// What counts is that the program runs and reaches the Nanit service.
func (status HealthStatus) Check(now time.Time) (healthy bool, reason string) {
	if age := now.Sub(status.Time); age > healthStaleAfter {
		return false, fmt.Sprintf("the program has not reported for %v", age.Round(time.Second))
	}

	without := now.Sub(status.LastConnected).Round(time.Second)

	switch {
	case !status.Ready && without > healthConnectGrace:
		return false, fmt.Sprintf("the program has not finished its start after %v", without)
	case !status.Ready:
		return true, "starting"
	case status.Cameras == 0:
		return true, "running, the account has no camera"
	case status.Connected == 0 && without > healthConnectGrace:
		return false, fmt.Sprintf("no camera has been connected for %v", without)
	case status.Connected == 0:
		return true, fmt.Sprintf("no camera connected for %v, still trying", without)
	}

	return true, fmt.Sprintf("connected to %v of %v cameras", status.Connected, status.Cameras)
}

// ReadHealthStatus reads the status that a running program has written
func ReadHealthStatus(filename string) (HealthStatus, error) {
	status := HealthStatus{}

	data, err := os.ReadFile(filename)
	if err != nil {
		return status, err
	}

	return status, json.Unmarshal(data, &status)
}

func writeHealthStatus(filename string, status HealthStatus) error {
	data, err := json.Marshal(status)
	if err != nil {
		return err
	}

	// A new file that takes the place of the old one in one step, so
	// that a reader never finds half a file
	temp := filepath.Join(filepath.Dir(filename), "."+filepath.Base(filename)+".tmp")

	if err := os.WriteFile(temp, data, 0o644); err != nil {
		return err
	}

	return os.Rename(temp, filename)
}

// healthReporter writes the health file at an interval until ctx is done.
type healthReporter struct {
	filename string
	states   *baby.StateManager
	started  time.Time

	// cameras - nil until the list of cameras is known
	cameras       chan []string
	lastConnected time.Time
	failed        bool
}

func newHealthReporter(filename string, states *baby.StateManager) *healthReporter {
	now := time.Now()

	return &healthReporter{
		filename:      filename,
		states:        states,
		started:       now,
		cameras:       make(chan []string, 1),
		lastConnected: now,
	}
}

// ready tells the reporter which cameras the program serves
func (reporter *healthReporter) ready(babyUIDs []string) {
	reporter.cameras <- babyUIDs
}

func (reporter *healthReporter) status(ready bool, babyUIDs []string, now time.Time) HealthStatus {
	connected := 0

	for _, babyUID := range babyUIDs {
		if alive := reporter.states.GetBabyState(babyUID).IsWebsocketAlive; alive != nil && *alive {
			connected++
		}
	}

	if connected > 0 {
		reporter.lastConnected = now
	}

	return HealthStatus{Time: now, Ready: ready, Cameras: len(babyUIDs), Connected: connected, LastConnected: reporter.lastConnected}
}

func (reporter *healthReporter) run(ctx utils.GracefulContext) {
	ticker := time.NewTicker(healthInterval)
	defer ticker.Stop()
	defer os.Remove(reporter.filename)

	ready := false
	var babyUIDs []string

	for {
		err := writeHealthStatus(reporter.filename, reporter.status(ready, babyUIDs, time.Now()))

		// Said once, not at every interval
		if err != nil && !reporter.failed {
			log.Warn().Str("filename", reporter.filename).Err(err).Msg("Unable to write the health file. The command healthcheck will report the program as not working")
		}
		reporter.failed = err != nil

		select {
		case <-ctx.Done():
			return
		case babyUIDs = <-reporter.cameras:
			ready = true
		case <-ticker.C:
		}
	}
}
