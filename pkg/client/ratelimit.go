package client

import (
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
)

// rateLimitBasePause - pause after the first answer 429 (too many
// requests) in a row. It doubles with each further one, up to
// rateLimitMaxPause. A longer wait that the server names in its
// Retry-After header is used instead, up to the same limit.
const rateLimitBasePause = time.Minute
const rateLimitMaxPause = 30 * time.Minute

// RateLimitedError - a request was not sent, because the server has
// answered an earlier one with 429 and the pause after that is not over
type RateLimitedError struct {
	Host  string
	Until time.Time
}

func (e *RateLimitedError) Error() string {
	return fmt.Sprintf("%v has asked for fewer requests, none is sent for another %v", e.Host, time.Until(e.Until).Round(time.Second))
}

// rateLimitTransport holds back every request to a host that has answered
// with 429, until a pause is over. The parts of the program that try
// again after a failure do so every 30 to 60 seconds for as long as it
// takes. Against a server that asks for fewer requests that keeps the
// limit in place, and it can get an account flagged. With this transport
// those tries go on, but they fail here, without a request, until the
// pause is over.
//
// The count is per host, so that a limit of one server does not hold
// back another.
type rateLimitTransport struct {
	next     http.RoundTripper
	base     time.Duration
	max      time.Duration
	now      func() time.Time
	disabled bool

	mu    sync.Mutex
	hosts map[string]*rateLimitState
}

type rateLimitState struct {
	// in a row - answers 429 without another answer in between
	inARow int
	until  time.Time
}

func newRateLimitTransport(next http.RoundTripper) *rateLimitTransport {
	return &rateLimitTransport{
		next:  next,
		base:  rateLimitBasePause,
		max:   rateLimitMaxPause,
		now:   time.Now,
		hosts: make(map[string]*rateLimitState),
	}
}

func (t *rateLimitTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.disabled {
		return t.next.RoundTrip(req)
	}

	host := req.URL.Host

	t.mu.Lock()
	state := t.hosts[host]
	if state != nil && t.now().Before(state.until) {
		until := state.until
		t.mu.Unlock()
		return nil, &RateLimitedError{Host: host, Until: until}
	}
	t.mu.Unlock()

	res, err := t.next.RoundTrip(req)
	if err != nil {
		// No answer says nothing about the limit
		return res, err
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	if res.StatusCode != http.StatusTooManyRequests {
		delete(t.hosts, host)
		return res, nil
	}

	state = t.hosts[host]
	if state == nil {
		state = &rateLimitState{}
		t.hosts[host] = state
	}

	state.inARow++

	pause := t.max
	if shift := state.inARow - 1; shift < 16 && t.base<<shift < t.max {
		pause = t.base << shift
	}

	if asked := retryAfter(res.Header.Get("Retry-After"), t.now()); asked > pause {
		pause = asked
		if pause > t.max {
			pause = t.max
		}
	}

	state.until = t.now().Add(pause)

	log.Warn().Str("host", host).Int("in_a_row", state.inARow).Str("pause", pause.String()).
		Msg("The server asks for fewer requests (429). No request is sent to it until the pause is over")

	return res, nil
}

// retryAfter reads a Retry-After header: a number of seconds, or a date.
// It returns 0 for a header that is empty or cannot be read.
func retryAfter(header string, now time.Time) time.Duration {
	if header == "" {
		return 0
	}

	if seconds, err := strconv.Atoi(header); err == nil {
		if seconds < 0 {
			return 0
		}
		return time.Duration(seconds) * time.Second
	}

	if date, err := http.ParseTime(header); err == nil && date.After(now) {
		return date.Sub(now)
	}

	return 0
}
