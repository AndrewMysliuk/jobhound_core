package utils

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// DefaultPaceCooldown is how long a paced client holds off after a 429.
const DefaultPaceCooldown = 30 * time.Second

// maxPaceCooldown caps what a Retry-After header can ask for, so one unlucky answer
// cannot park the source for the rest of the run.
const maxPaceCooldown = 5 * time.Minute

// PacedClient returns a client whose requests are spaced by at least minInterval and
// which backs off after a 429. The pace is shared by every caller of the returned
// client, so lanes of the same source running at once still add up to one request
// stream — which is what a per-IP rate limit actually counts.
//
// The client's own Timeout moves into the transport and starts when the request
// leaves the queue: time spent waiting for a slot is not the server being slow, and
// charging it against the timeout would fail requests that never went out.
//
// minInterval <= 0 returns base unchanged. cooldown <= 0 means DefaultPaceCooldown.
func PacedClient(base *http.Client, minInterval, cooldown time.Duration) *http.Client {
	if minInterval <= 0 {
		return base
	}
	if base == nil {
		base = NewHTTPClient()
	}
	if cooldown <= 0 {
		cooldown = DefaultPaceCooldown
	}
	inner := base.Transport
	if inner == nil {
		inner = http.DefaultTransport
	}
	out := *base
	out.Transport = &pacedTransport{
		base:       inner,
		interval:   minInterval,
		cooldown:   cooldown,
		perRequest: base.Timeout,
	}
	out.Timeout = 0
	return &out
}

// pacedTransport hands out send slots in order of arrival: each request takes the next
// free slot and moves the mark on, so waiting goroutines queue instead of bunching up.
type pacedTransport struct {
	base     http.RoundTripper
	interval time.Duration
	cooldown time.Duration
	// perRequest bounds one round trip, counted from the moment it leaves the queue.
	perRequest time.Duration

	mu   sync.Mutex
	next time.Time
}

func (t *pacedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := t.waitTurn(req.Context()); err != nil {
		return nil, err
	}
	cancel := context.CancelFunc(func() {})
	if t.perRequest > 0 {
		ctx, c := context.WithTimeout(req.Context(), t.perRequest)
		cancel = c
		req = req.Clone(ctx)
	}
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		cancel()
		return nil, err
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		t.backOff(req.Context(), resp)
	}
	// The deadline has to outlive RoundTrip, so it is released when the body is closed.
	resp.Body = &cancelOnClose{ReadCloser: resp.Body, cancel: cancel}
	return resp, nil
}

// waitTurn claims the next slot and sleeps until it comes up.
func (t *pacedTransport) waitTurn(ctx context.Context) error {
	t.mu.Lock()
	now := time.Now()
	slot := t.next
	if slot.Before(now) {
		slot = now
	}
	t.next = slot.Add(t.interval)
	t.mu.Unlock()

	d := time.Until(slot)
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// backOff pushes the next slot past the cooldown, or past Retry-After when the server
// named one. Requests already waiting keep their slots: the point is to stop feeding a
// limiter that has just said no, not to punish the whole queue twice over.
func (t *pacedTransport) backOff(ctx context.Context, resp *http.Response) {
	wait := t.cooldown
	if d, ok := retryAfter(resp); ok {
		wait = d
	}
	if wait > maxPaceCooldown {
		wait = maxPaceCooldown
	}
	t.mu.Lock()
	after := time.Now().Add(wait)
	if t.next.Before(after) {
		t.next = after
	}
	t.mu.Unlock()
	slog.WarnContext(ctx, "rate limited, pausing requests to this host",
		"host", resp.Request.URL.Host, "wait", wait)
}

// retryAfter reads the header in its delay-seconds form; an HTTP-date is ignored.
func retryAfter(resp *http.Response) (time.Duration, bool) {
	v := resp.Header.Get("Retry-After")
	if v == "" {
		return 0, false
	}
	secs, err := strconv.Atoi(v)
	if err != nil || secs <= 0 {
		return 0, false
	}
	return time.Duration(secs) * time.Second, true
}

// cancelOnClose releases a request's deadline once its body is closed.
type cancelOnClose struct {
	io.ReadCloser
	cancel context.CancelFunc
	once   sync.Once
}

func (c *cancelOnClose) Close() error {
	err := c.ReadCloser.Close()
	c.once.Do(c.cancel)
	return err
}
