package client

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The other tests of this package answer with 429 and expect the next
// request to be sent at once. The pause is tested here, with a transport
// of its own.
func init() {
	apiRateLimit.disabled = true
}

type limitedServer struct {
	server     *httptest.Server
	requests   atomic.Int32
	status     atomic.Int32
	retryAfter atomic.Value
}

func newLimitedServer(t *testing.T) *limitedServer {
	s := &limitedServer{}
	s.status.Store(http.StatusTooManyRequests)
	s.retryAfter.Store("")

	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.requests.Add(1)
		if header := s.retryAfter.Load().(string); header != "" {
			w.Header().Set("Retry-After", header)
		}
		w.WriteHeader(int(s.status.Load()))
	}))
	t.Cleanup(s.server.Close)

	return s
}

func get(t *testing.T, client *http.Client, url string) (int, error) {
	res, err := client.Get(url)
	if err != nil {
		return 0, err
	}
	res.Body.Close()
	return res.StatusCode, nil
}

func TestRateLimitHoldsRequestsBackAndDoublesThePause(t *testing.T) {
	s := newLimitedServer(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	transport := newRateLimitTransport(http.DefaultTransport)
	transport.now = func() time.Time { return now }
	client := &http.Client{Transport: transport}

	status, err := get(t, client, s.server.URL)
	require.NoError(t, err)
	assert.Equal(t, http.StatusTooManyRequests, status)

	// Inside the pause no request reaches the server
	now = now.Add(59 * time.Second)
	_, err = get(t, client, s.server.URL)
	var limited *RateLimitedError
	require.True(t, errors.As(err, &limited))
	assert.EqualValues(t, 1, s.requests.Load())

	// After it the next one does, and a second 429 doubles the pause
	now = now.Add(2 * time.Second)
	_, err = get(t, client, s.server.URL)
	require.NoError(t, err)
	assert.EqualValues(t, 2, s.requests.Load())

	now = now.Add(119 * time.Second)
	_, err = get(t, client, s.server.URL)
	require.Error(t, err)
	assert.EqualValues(t, 2, s.requests.Load())

	// Another answer ends the count
	now = now.Add(2 * time.Second)
	s.status.Store(http.StatusOK)
	status, err = get(t, client, s.server.URL)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, status)

	s.status.Store(http.StatusTooManyRequests)
	_, err = get(t, client, s.server.URL)
	require.NoError(t, err)

	now = now.Add(61 * time.Second)
	_, err = get(t, client, s.server.URL)
	require.NoError(t, err, "the pause starts at the base again after another answer")
}

func TestRateLimitUsesRetryAfterUpToTheLimit(t *testing.T) {
	s := newLimitedServer(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	transport := newRateLimitTransport(http.DefaultTransport)
	transport.now = func() time.Time { return now }
	client := &http.Client{Transport: transport}

	s.retryAfter.Store("600")
	_, err := get(t, client, s.server.URL)
	require.NoError(t, err)

	now = now.Add(9 * time.Minute)
	_, err = get(t, client, s.server.URL)
	require.Error(t, err)

	// A wait of a day is cut to the limit
	now = now.Add(2 * time.Minute)
	s.retryAfter.Store("86400")
	_, err = get(t, client, s.server.URL)
	require.NoError(t, err)

	now = now.Add(rateLimitMaxPause + time.Second)
	_, err = get(t, client, s.server.URL)
	require.NoError(t, err)
	assert.EqualValues(t, 3, s.requests.Load())
}

func TestRateLimitOfOneHostLeavesAnotherAlone(t *testing.T) {
	limited := newLimitedServer(t)
	other := newLimitedServer(t)
	other.status.Store(http.StatusOK)

	client := &http.Client{Transport: newRateLimitTransport(http.DefaultTransport)}

	_, err := get(t, client, limited.server.URL)
	require.NoError(t, err)
	_, err = get(t, client, limited.server.URL)
	require.Error(t, err)

	status, err := get(t, client, other.server.URL)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, status)
}

func TestRateLimitedRequestCountsAsTemporary(t *testing.T) {
	err := temporary("HTTP request failed: %w", &RateLimitedError{Host: "api", Until: time.Now().Add(time.Minute)})
	assert.True(t, IsTemporary(err))
}

func TestRetryAfter(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	assert.Equal(t, time.Duration(0), retryAfter("", now))
	assert.Equal(t, time.Duration(0), retryAfter("soon", now))
	assert.Equal(t, time.Duration(0), retryAfter("-5", now))
	assert.Equal(t, 120*time.Second, retryAfter("120", now))
	assert.Equal(t, 90*time.Second, retryAfter(now.Add(90*time.Second).Format(http.TimeFormat), now))
}
