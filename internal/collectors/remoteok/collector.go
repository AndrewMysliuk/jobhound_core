// Package remoteok implements the Remote OK public JSON collector.
//
// The feed is the last ~100 jobs over ~3.5 days: one GET, no key, no pagination
// (?page=2 repeats the same body, ?tag= returns no jobs). Element [0] of the array
// is a {last_updated, legal} header, not a job. `location` is a ready-made enum
// ("US Only", "Europe", "EMEA", "UK Only", "Worldwide", …) that feeds gate_location
// without parsing; it arrives double-encoded on some rows, hence utils.RepairDoubleEncodedUTF8.
// The API terms in that header require a followed backlink to Remote OK.
package remoteok

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/andrewmysliuk/jobhound_core/internal/collectors/utils"
	"github.com/andrewmysliuk/jobhound_core/internal/domain/schema"
)

// SourceName is the normative Job.Source value (contracts/collector.md).
const SourceName = "remoteok"

// DefaultAPIURL is the whole-feed JSON endpoint. It takes no key and has no working
// pagination or query axis: "?page=2" is byte-identical and "?tag=" returns zero jobs,
// so this collector is one GET and implements no QueryFetcher.
const DefaultAPIURL = "https://remoteok.com/api"

// RemoteOK fetches the ~100-row feed via a single GET JSON call (Tier 2).
type RemoteOK struct {
	HTTPClient *http.Client
	Countries  *utils.CountryResolver
	// APIURL defaults to DefaultAPIURL.
	APIURL string
	// MaxJobs stops after this many jobs (0 = unlimited).
	MaxJobs int
}

// Name implements collectors.Collector.
func (*RemoteOK) Name() string { return SourceName }

// Fetch implements collectors.Collector: one GET, element [0] skipped, the rest mapped.
func (c *RemoteOK) Fetch(ctx context.Context) ([]schema.Job, error) {
	wires, err := c.getJobs(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]schema.Job, 0, len(wires))
	for _, w := range wires {
		j, err := jobFromWire(c.Countries, w)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
		if c.MaxJobs > 0 && len(out) >= c.MaxJobs {
			break
		}
	}
	return out, nil
}

// getJobs decodes the top-level array and drops element [0], the {last_updated, legal} header.
func (c *RemoteOK) getJobs(ctx context.Context) ([]jobWire, error) {
	client := c.HTTPClient
	if client == nil {
		client = utils.NewHTTPClient()
	}
	rawURL := strings.TrimSpace(c.APIURL)
	if rawURL == "" {
		rawURL = DefaultAPIURL
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, http.NoBody)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	utils.SetCollectorUserAgent(req)

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, fmt.Errorf("remoteok: HTTP 429 Too Many Requests; backoff per operator guidance (https://remoteok.com/api)")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := string(body)
		if len(snippet) > 200 {
			snippet = snippet[:200] + "…"
		}
		return nil, fmt.Errorf("remoteok: HTTP %s: %s", resp.Status, strings.TrimSpace(snippet))
	}

	var elems []json.RawMessage
	if err := json.Unmarshal(body, &elems); err != nil {
		return nil, fmt.Errorf("remoteok: decode feed: %w", err)
	}
	if len(elems) == 0 {
		return nil, fmt.Errorf("remoteok: empty feed array (expected the legal header element)")
	}
	wires := make([]jobWire, 0, len(elems)-1)
	for i, raw := range elems[1:] {
		var w jobWire
		if err := json.Unmarshal(raw, &w); err != nil {
			return nil, fmt.Errorf("remoteok: decode job element %d: %w", i+1, err)
		}
		wires = append(wires, w)
	}
	return wires, nil
}
