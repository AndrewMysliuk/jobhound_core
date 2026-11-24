package echojobs

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/andrewmysliuk/jobhound_core/internal/collectors/browserfetch"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/utils"
	"github.com/andrewmysliuk/jobhound_core/internal/domain/schema"
)

// DefaultInterRequestDelay is applied after each browser load when InterRequestDelay is zero.
const DefaultInterRequestDelay = 1500 * time.Millisecond

// DefaultMaxDetails caps detail loads per lane when MaxDetails is 0.
// A lane page carries 24 cards behind the free tier, so this is the whole page by default.
const DefaultMaxDetails = 24

// Echojobs fetches one free SEO lane page then the detail page of every surviving row.
// Documents go through browserfetch (rod): plain HTTP gets 429 + the Vercel checkpoint.
type Echojobs struct {
	HTMLDocumentFetcher browserfetch.HTMLDocumentFetcher
	Countries           *utils.CountryResolver
	// InterRequestDelay: 0 → DefaultInterRequestDelay; negative → no delay; >0 → explicit delay.
	InterRequestDelay time.Duration
	// MaxDetails: 0 → DefaultMaxDetails; -1 → no cap; >0 → explicit cap on detail loads per lane.
	MaxDetails int
	// AllowCountries holds the ISO alpha-2 codes the listing prefilter keeps (nil = keep every row).
	// It is a collector config field, not a profile value — collectors do not read profiles.
	AllowCountries map[string]struct{}
}

// Name implements collectors.Collector.
func (*Echojobs) Name() string { return SourceName }

// Fetch implements collectors.Collector by running the default lane.
func (c *Echojobs) Fetch(ctx context.Context) ([]schema.Job, error) {
	return c.FetchWithQuery(ctx, DefaultLane)
}

// FetchWithQuery implements collectors.QueryFetcher, where the query is the lane slug
// (the same contract wellfound uses for role slugs). An unknown slug is an error.
func (c *Echojobs) FetchWithQuery(ctx context.Context, query string) ([]schema.Job, error) {
	if c == nil || c.HTMLDocumentFetcher == nil {
		return nil, fmt.Errorf("echojobs: HTMLDocumentFetcher is nil")
	}
	slug := strings.TrimSpace(query)
	if slug == "" {
		slug = DefaultLane
	}
	lane, err := NormalizeLane(slug)
	if err != nil {
		return nil, err
	}

	body, err := c.get(ctx, LaneURL(lane))
	if err != nil {
		return nil, err
	}
	rows, err := ParseLaneHTML(body)
	if err != nil {
		return nil, err
	}

	maxDetails := c.maxDetailsEffective()
	var out []schema.Job
	seen := make(map[string]struct{}, len(rows))
	details := 0
	for _, row := range rows {
		if !KeepRow(c.Countries, c.AllowCountries, row) {
			continue
		}
		if maxDetails > 0 && details >= maxDetails {
			break
		}
		details++
		detailURL, err := JobDetailURL(row.Path)
		if err != nil {
			slog.WarnContext(ctx, "echojobs: skip row", "source", SourceName, "lane", lane, "err", err)
			continue
		}
		detailBody, err := c.get(ctx, detailURL)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, err
			}
			slog.WarnContext(ctx, "echojobs: detail fetch failed", "source", SourceName, "url", detailURL, "err", err)
			continue
		}
		detail, err := ParseJobDetailHTML(string(detailBody), c.Countries, row.LocationText)
		if err != nil {
			slog.WarnContext(ctx, "echojobs: detail parse failed", "source", SourceName, "url", detailURL, "err", err)
			continue
		}
		job, err := JobFromDetail(row, detail)
		if err != nil {
			slog.WarnContext(ctx, "echojobs: map failed", "source", SourceName, "url", detailURL, "err", err)
			continue
		}
		if _, dup := seen[job.ID]; dup {
			continue
		}
		seen[job.ID] = struct{}{}
		out = append(out, job)
	}
	return out, nil
}

func (c *Echojobs) get(ctx context.Context, rawURL string) ([]byte, error) {
	body, err := c.HTMLDocumentFetcher.FetchHTMLDocument(ctx, rawURL)
	if err != nil {
		return nil, fmt.Errorf("echojobs: GET %s: %w", rawURL, err)
	}
	if err := sleepFor(ctx, c.interDelay()); err != nil {
		return nil, err
	}
	return body, nil
}

func (c *Echojobs) interDelay() time.Duration {
	if c == nil || c.InterRequestDelay == 0 {
		return DefaultInterRequestDelay
	}
	if c.InterRequestDelay < 0 {
		return 0
	}
	return c.InterRequestDelay
}

func (c *Echojobs) maxDetailsEffective() int {
	if c == nil || c.MaxDetails == 0 {
		return DefaultMaxDetails
	}
	if c.MaxDetails < 0 {
		return 0
	}
	return c.MaxDetails
}

func sleepFor(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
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
