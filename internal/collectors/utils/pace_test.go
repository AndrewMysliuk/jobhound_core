package utils

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPacedClient_spacesRequests(t *testing.T) {
	t.Parallel()

	var mu sync.Mutex
	var at []time.Time
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		at = append(at, time.Now())
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	const interval = 40 * time.Millisecond
	client := PacedClient(srv.Client(), interval, time.Second)

	// Lanes of one source share the client, so their requests share the pace.
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := client.Get(srv.URL)
			if err == nil {
				_ = resp.Body.Close()
			}
		}()
	}
	wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, at, 4)
	for i := 1; i < len(at); i++ {
		gap := at[i].Sub(at[i-1])
		require.GreaterOrEqual(t, gap, interval/2, "request %d came %s after the one before", i, gap)
	}
	require.GreaterOrEqual(t, at[3].Sub(at[0]), 2*interval)
}

func TestPacedClient_backsOffAfter429(t *testing.T) {
	t.Parallel()

	var mu sync.Mutex
	var at []time.Time
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		n := len(at)
		at = append(at, time.Now())
		mu.Unlock()
		if n == 0 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	const cooldown = 150 * time.Millisecond
	client := PacedClient(srv.Client(), time.Millisecond, cooldown)

	for range 2 {
		resp, err := client.Get(srv.URL)
		require.NoError(t, err)
		_ = resp.Body.Close()
	}

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, at, 2)
	require.GreaterOrEqual(t, at[1].Sub(at[0]), cooldown/2, "the request after a 429 did not wait out the cooldown")
}

func TestPacedClient_contextCancelWhileWaiting(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	client := PacedClient(srv.Client(), 10*time.Second, time.Second)
	resp, err := client.Get(srv.URL) // takes the first slot, goes straight out
	require.NoError(t, err)
	_ = resp.Body.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, http.NoBody)
	require.NoError(t, err)
	_, err = client.Do(req) // waits for the next slot, 10s away
	require.Error(t, err)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestPacedClient_zeroIntervalReturnsBase(t *testing.T) {
	t.Parallel()
	base := NewHTTPClient()
	require.Same(t, base, PacedClient(base, 0, time.Second))
}

func TestPacedClient_queueWaitDoesNotEatTheTimeout(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	base := srv.Client()
	base.Timeout = 300 * time.Millisecond
	// Each request waits far longer in the queue than one request is allowed to take.
	client := PacedClient(base, 500*time.Millisecond, time.Second)

	var wg sync.WaitGroup
	errs := make([]error, 3)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := client.Get(srv.URL)
			errs[i] = err
			if err == nil {
				_ = resp.Body.Close()
			}
		}()
	}
	wg.Wait()
	for i, err := range errs {
		require.NoError(t, err, "request %d died waiting for its slot", i)
	}
}

func TestPacedClient_perRequestTimeoutStillApplies(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
			w.WriteHeader(http.StatusOK)
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)

	base := srv.Client()
	base.Timeout = 150 * time.Millisecond
	client := PacedClient(base, time.Millisecond, time.Second)

	start := time.Now()
	_, err := client.Get(srv.URL)
	require.Error(t, err)
	require.Less(t, time.Since(start), time.Second, "the per-request timeout did not fire")
}

func TestPacedClient_honoursRetryAfter(t *testing.T) {
	t.Parallel()

	var mu sync.Mutex
	var at []time.Time
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		n := len(at)
		at = append(at, time.Now())
		mu.Unlock()
		if n == 0 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	// The cooldown is tiny, so only Retry-After can account for a one-second gap.
	client := PacedClient(srv.Client(), time.Millisecond, 10*time.Millisecond)
	for range 2 {
		resp, err := client.Get(srv.URL)
		require.NoError(t, err)
		_ = resp.Body.Close()
	}

	mu.Lock()
	defer mu.Unlock()
	require.GreaterOrEqual(t, at[1].Sub(at[0]), 900*time.Millisecond)
}
