package europeremotely

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/andrewmysliuk/jobhound_core/internal/collectors/utils"
)

var erjNonceRE = regexp.MustCompile(`var\s+ERJ\s*=\s*\{[\s\S]*?nonce\s*:\s*'([^']+)'`)

// cacheBustParam is the query parameter added to homepage reads to miss the page cache.
const cacheBustParam = "erj_nocache"

// DiscoverNonce loads the public homepage and extracts the ERJ AJAX nonce (inline script).
func DiscoverNonce(ctx context.Context, client *http.Client) (string, error) {
	return DiscoverNonceFromURL(ctx, client, DefaultSiteBaseURL)
}

// DiscoverNonceFromURL is like DiscoverNonce but uses an explicit homepage URL (e.g. httptest server).
func DiscoverNonceFromURL(ctx context.Context, client *http.Client, homeURL string) (string, error) {
	if client == nil {
		client = utils.NewHTTPClient()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cacheBusted(homeURL), http.NoBody)
	if err != nil {
		return "", err
	}
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("Pragma", "no-cache")
	utils.SetCollectorUserAgent(req)
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("europe remotely: homepage: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("europe remotely: homepage: HTTP %s", resp.Status)
	}
	m := erjNonceRE.FindSubmatch(b)
	if len(m) < 2 {
		return "", fmt.Errorf("europe remotely: nonce not found in homepage")
	}
	return strings.TrimSpace(string(m[1])), nil
}

// cacheBusted appends a throwaway query parameter to raw. The homepage is served
// from a page cache that keeps the ERJ nonce of whoever warmed it, and that nonce
// is long dead by the time a run reads it; a query string misses the cache and the
// response then carries a nonce admin-ajax actually accepts.
func cacheBusted(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	q := u.Query()
	q.Set(cacheBustParam, strconv.FormatInt(time.Now().UnixNano(), 36))
	u.RawQuery = q.Encode()
	return u.String()
}
