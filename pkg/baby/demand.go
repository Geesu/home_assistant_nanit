package baby

import (
	"sync"
	"time"
)

// Demand tells whether anyone wants the stream of a camera right now. It
// is used when the stream runs on demand only: the RTMP server reports
// each viewer that comes and goes, and the stream keeper asks the camera
// for its stream while it is wanted and stops it when it is not.
//
// A stream stays wanted for a while after its last viewer has left. A
// viewer that comes back within that time, like a dashboard that fetches
// one picture after the other, finds the stream running.
type Demand struct {
	idle time.Duration

	mu          sync.Mutex
	byUID       map[string]*demandEntry
	subscribers map[*func(babyUID string)]struct{}
}

type demandEntry struct {
	viewers int
	wanted  bool

	// timer - ends the demand when no viewer has come back. Each one
	// knows its own number, so that a timer that a viewer has overtaken
	// changes nothing.
	timer    *time.Timer
	timerSeq int
}

// NewDemand - idle is how long a stream stays wanted after its last
// viewer has left
func NewDemand(idle time.Duration) *Demand {
	return &Demand{
		idle:        idle,
		byUID:       make(map[string]*demandEntry),
		subscribers: make(map[*func(babyUID string)]struct{}),
	}
}

func (demand *Demand) entry(babyUID string) *demandEntry {
	entry := demand.byUID[babyUID]
	if entry == nil {
		entry = &demandEntry{}
		demand.byUID[babyUID] = entry
	}

	return entry
}

// Enter records a viewer of the stream of a baby. The function it
// returns records that the viewer has left; it can be called more than
// once.
func (demand *Demand) Enter(babyUID string) (leave func()) {
	demand.mu.Lock()
	entry := demand.entry(babyUID)
	entry.viewers++
	entry.timerSeq++

	if entry.timer != nil {
		entry.timer.Stop()
		entry.timer = nil
	}

	changed := !entry.wanted
	entry.wanted = true
	demand.mu.Unlock()

	if changed {
		demand.notify(babyUID)
	}

	var once sync.Once

	return func() {
		once.Do(func() { demand.leave(babyUID) })
	}
}

func (demand *Demand) leave(babyUID string) {
	demand.mu.Lock()
	defer demand.mu.Unlock()

	entry := demand.entry(babyUID)
	entry.viewers--

	if entry.viewers > 0 {
		return
	}

	entry.timerSeq++
	seq := entry.timerSeq

	entry.timer = time.AfterFunc(demand.idle, func() {
		demand.mu.Lock()
		expired := entry.timerSeq == seq && entry.viewers == 0 && entry.wanted
		if expired {
			entry.wanted = false
			entry.timer = nil
		}
		demand.mu.Unlock()

		if expired {
			demand.notify(babyUID)
		}
	})
}

// Wanted reports whether the stream of the baby is wanted: it has a
// viewer, or the last one has left only a moment ago.
func (demand *Demand) Wanted(babyUID string) bool {
	demand.mu.Lock()
	defer demand.mu.Unlock()

	entry := demand.byUID[babyUID]

	return entry != nil && entry.wanted
}

// Subscribe registers a function that is called whenever the answer of
// Wanted changes for a baby. The function it returns ends that.
func (demand *Demand) Subscribe(callback func(babyUID string)) func() {
	demand.mu.Lock()
	demand.subscribers[&callback] = struct{}{}
	demand.mu.Unlock()

	return func() {
		demand.mu.Lock()
		delete(demand.subscribers, &callback)
		demand.mu.Unlock()
	}
}

func (demand *Demand) notify(babyUID string) {
	demand.mu.Lock()
	callbacks := make([]func(string), 0, len(demand.subscribers))
	for callback := range demand.subscribers {
		callbacks = append(callbacks, *callback)
	}
	demand.mu.Unlock()

	for _, callback := range callbacks {
		callback(babyUID)
	}
}
