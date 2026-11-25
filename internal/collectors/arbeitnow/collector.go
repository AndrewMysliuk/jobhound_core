// Package arbeitnow implements the arbeitnow.com free job-board API collector.
//
// The feed is one unfiltered firehose: ~6.7k rows over ~37 pages, of which only a
// couple of dozen are relevant to a stack profile. The API has no search parameter,
// so relevance is a collector-side prefilter (see KeepRow) that runs on the list rows
// before any detail fetch or job construction — without it the source would push
// thousands of 4 KB descriptions into the paid enrich stage every run.
package arbeitnow

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/andrewmysliuk/jobhound_core/internal/collectors/utils"
	"github.com/andrewmysliuk/jobhound_core/internal/domain/schema"
)

// SourceName is the normative Job.Source value (contracts/collector.md).
const SourceName = "arbeitnow"

// DefaultAPIURL is the public job-board API. No key, no search parameter.
const DefaultAPIURL = "https://www.arbeitnow.com/api/job-board-api"

// DefaultMaxPages caps paging when MaxPages is 0.
// The feed measured 37 pages with a decaying page size (300 → 200 → 150 → 21),
// so 40 walks the whole thing with a little headroom.
const DefaultMaxPages = 40

// DefaultInterRequestDelay is the pause after each request when InterRequestDelay is 0.
// The board answers with x-ratelimit-limit: 50 and 429s on a tight loop; 1.5s measured safe.
const DefaultInterRequestDelay = 1500 * time.Millisecond

// RateLimitPerMinute is the x-ratelimit-limit value the board publishes; named in the 429 error.
const RateLimitPerMinute = 50

// Arbeitnow fetches the arbeitnow job-board API, then (unless SkipDetail) the job page
// and the apply redirect of every row the prefilter kept.
type Arbeitnow struct {
	HTTPClient *http.Client
	Countries  *utils.CountryResolver
	// APIURL defaults to DefaultAPIURL.
	APIURL string
	// MaxPages: 0 → DefaultMaxPages; negative → no page cap; >0 → explicit cap.
	MaxPages int
	// InterRequestDelay: 0 → DefaultInterRequestDelay; negative → no delay; >0 → explicit delay.
	InterRequestDelay time.Duration
	// Keywords is the relevance allow set matched against list title + tags.
	// Empty means DefaultKeywords(). It is a collector config field, not a profile value —
	// collectors do not read profiles.
	Keywords []string
	// SkipDetail turns off the job-page and apply-redirect fetches (JOBHOUND_COLLECTOR_ARBEITNOW_FETCH_DETAIL=0).
	// List-only rows carry no hiring country and no ApplyURL, and nothing is dropped as expired.
	SkipDetail bool
	// MaxJobs stops after this many kept jobs (0 = unlimited).
	MaxJobs int
	// Now is the clock used to drop listings whose validThrough has passed.
	Now func() time.Time
}

// Name implements collectors.Collector.
func (*Arbeitnow) Name() string { return SourceName }

// Fetch implements collectors.Collector. It pages ?page=N from 1 and stops on an empty
// data array: meta carries no total and links.last is null, so neither is trusted.
func (c *Arbeitnow) Fetch(ctx context.Context) ([]schema.Job, error) {
	client := c.httpClient()
	detailClient := noRedirectClient(client)
	keywords := c.keywords()
	maxPages := c.maxPagesEffective()

	seen := make(map[string]struct{})
	var out []schema.Job
	for page := 1; maxPages <= 0 || page <= maxPages; page++ {
		pageURL, err := c.pageURL(page)
		if err != nil {
			return nil, err
		}
		env, err := c.getEnvelope(ctx, client, pageURL)
		if err != nil {
			return nil, err
		}
		if len(env.Data) == 0 {
			break
		}
		for _, row := range env.Data {
			slug := strings.TrimSpace(row.Slug)
			if slug == "" {
				continue
			}
			if _, dup := seen[slug]; dup {
				continue
			}
			seen[slug] = struct{}{}
			if !KeepRow(row, keywords) {
				continue
			}
			job, ok, err := c.jobFromRow(ctx, detailClient, row)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			out = append(out, job)
			if c.MaxJobs > 0 && len(out) >= c.MaxJobs {
				return out, nil
			}
		}
		if err := c.pause(ctx); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// jobFromRow maps one kept list row and, unless SkipDetail, merges the job page and the
// apply redirect into it. ok is false when the row is dropped (expired, gone, or no apply
// redirect); such a row never fails the run.
func (c *Arbeitnow) jobFromRow(ctx context.Context, detailClient *http.Client, row jobWire) (schema.Job, bool, error) {
	job, err := jobFromWire(c.Countries, row)
	if err != nil {
		return schema.Job{}, false, err
	}
	if c.SkipDetail {
		return job, true, nil
	}
	if err := ctx.Err(); err != nil {
		return schema.Job{}, false, err
	}

	facts, ok, err := c.fetchDetail(ctx, detailClient, row.URL)
	if err != nil {
		return schema.Job{}, false, err
	}
	if !ok {
		// 410 Gone or an unreadable job page: the listing is already expired upstream.
		return schema.Job{}, false, nil
	}
	if !facts.ValidThrough.IsZero() && facts.ValidThrough.Before(c.now()) {
		return schema.Job{}, false, nil
	}
	applyURL, ok, err := c.fetchApplyURL(ctx, detailClient, row.URL)
	if err != nil {
		return schema.Job{}, false, err
	}
	if !ok {
		// The apply endpoint did not answer a 302 to an employer ATS.
		return schema.Job{}, false, nil
	}
	mergeDetail(&job, facts, applyURL)
	return job, true, nil
}

func (c *Arbeitnow) getEnvelope(ctx context.Context, client *http.Client, rawURL string) (apiEnvelope, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, http.NoBody)
	if err != nil {
		return apiEnvelope{}, err
	}
	req.Header.Set("Accept", "application/json")
	utils.SetCollectorUserAgent(req)

	resp, err := client.Do(req)
	if err != nil {
		return apiEnvelope{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return apiEnvelope{}, err
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return apiEnvelope{}, fmt.Errorf(
			"arbeitnow: HTTP 429 Too Many Requests; the board publishes x-ratelimit-limit: %d, raise InterRequestDelay (currently %s)",
			RateLimitPerMinute, c.interRequestDelay())
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := strings.TrimSpace(string(body))
		if len(snippet) > 200 {
			snippet = snippet[:200] + "…"
		}
		return apiEnvelope{}, fmt.Errorf("arbeitnow: HTTP %s: %s", resp.Status, snippet)
	}
	var env apiEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return apiEnvelope{}, fmt.Errorf("arbeitnow: decode envelope: %w", err)
	}
	return env, nil
}

func (c *Arbeitnow) pageURL(page int) (string, error) {
	base := strings.TrimSpace(c.APIURL)
	if base == "" {
		base = DefaultAPIURL
	}
	u, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("arbeitnow api url: %w", err)
	}
	q := u.Query()
	q.Set("page", strconv.Itoa(page))
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func (c *Arbeitnow) httpClient() *http.Client {
	if c != nil && c.HTTPClient != nil {
		return c.HTTPClient
	}
	return utils.NewHTTPClient()
}

func (c *Arbeitnow) keywords() []string {
	if c != nil && len(c.Keywords) > 0 {
		return c.Keywords
	}
	return DefaultKeywords()
}

// maxPagesEffective turns the MaxPages contract into a loop bound: <= 0 means no cap.
func (c *Arbeitnow) maxPagesEffective() int {
	switch {
	case c == nil || c.MaxPages == 0:
		return DefaultMaxPages
	case c.MaxPages < 0:
		return 0
	default:
		return c.MaxPages
	}
}

func (c *Arbeitnow) interRequestDelay() time.Duration {
	switch {
	case c == nil || c.InterRequestDelay == 0:
		return DefaultInterRequestDelay
	case c.InterRequestDelay < 0:
		return 0
	default:
		return c.InterRequestDelay
	}
}

func (c *Arbeitnow) now() time.Time {
	if c != nil && c.Now != nil {
		return c.Now().UTC()
	}
	return time.Now().UTC()
}

// pause waits interRequestDelay, or returns early when ctx is done.
func (c *Arbeitnow) pause(ctx context.Context) error {
	d := c.interRequestDelay()
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
