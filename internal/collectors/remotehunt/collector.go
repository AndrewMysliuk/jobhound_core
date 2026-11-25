package remotehunt

import (
	"context"
	"net/http"
	"time"

	"github.com/andrewmysliuk/jobhound_core/internal/collectors/utils"
	"github.com/andrewmysliuk/jobhound_core/internal/domain/schema"
	domainutils "github.com/andrewmysliuk/jobhound_core/internal/domain/utils"
)

// RemoteHunt fetches remotehunt.app lanes over plain HTTP.
// One profile child is one lane slug: the query passed to FetchWithQuery is the lane.
type RemoteHunt struct {
	HTTPClient *http.Client
	Countries  *utils.CountryResolver
	// InterRequestDelay is applied after every GET when > 0.
	InterRequestDelay time.Duration
	// MaxPages caps lane pagination. 0 means MaxLanePages; anything above it is clamped,
	// because /page/11 is a 404 on this board.
	MaxPages int
	// Lanes is the lane allow-list. Empty means AllowedLanes().
	Lanes []string
	// Now is the clock used to turn a card's relative age into PostedAt.
	Now func() time.Time
}

// Name implements collectors.Collector.
func (*RemoteHunt) Name() string { return SourceName }

// Fetch implements collectors.Collector. It runs DefaultLane.
func (c *RemoteHunt) Fetch(ctx context.Context) ([]schema.Job, error) {
	return c.FetchWithQuery(ctx, "")
}

// FetchWithQuery implements collectors.QueryFetcher. The query is the lane slug;
// an empty query runs DefaultLane and an unknown slug errors without fetching.
func (c *RemoteHunt) FetchWithQuery(ctx context.Context, query string) ([]schema.Job, error) {
	slug := NormalizeLane(query)
	if slug == "" {
		slug = DefaultLane
	}
	lane, err := ValidateLane(slug, c.Lanes)
	if err != nil {
		return nil, err
	}
	client := c.httpClient()
	maxPages := c.maxPagesEffective()
	seen := make(map[string]struct{})
	var out []schema.Job
	for page := 1; page <= maxPages; page++ {
		pageURL, err := LanePageURL(lane, page)
		if err != nil {
			return nil, err
		}
		body, err := c.get(ctx, client, pageURL)
		if err != nil {
			return nil, err
		}
		parsed, err := parseLanePage(body, pageURL)
		if err != nil {
			return nil, err
		}
		if len(parsed.Cards) == 0 {
			break
		}
		jobs, err := c.jobsFromCards(ctx, client, parsed.Cards, seen)
		if err != nil {
			return nil, err
		}
		out = append(out, jobs...)
		if !parsed.HasNext {
			break
		}
	}
	return out, nil
}

// jobsFromCards fetches one detail page per card and merges it with the card facts.
// A detail fetch that fails or 404s drops that row and leaves the lane running.
func (c *RemoteHunt) jobsFromCards(ctx context.Context, client *http.Client, cards []laneCard, seen map[string]struct{}) ([]schema.Job, error) {
	var out []schema.Job
	for _, card := range cards {
		detailURL, err := DetailURL(card.DetailPath)
		if err != nil {
			continue
		}
		listing, err := utils.CanonicalListingURL(detailURL)
		if err != nil {
			continue
		}
		if _, dup := seen[listing]; dup {
			continue
		}
		seen[listing] = struct{}{}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		facts, err := c.fetchDetail(ctx, client, detailURL)
		if err != nil {
			continue
		}
		job, err := c.jobFrom(card, facts, listing)
		if err != nil {
			return nil, err
		}
		out = append(out, job)
	}
	return out, nil
}

// jobFrom merges the lane card (apply URL, fallback title/company, relative age) with the
// detail page facts (scope, posted date, description). SalaryRaw stays empty: this board
// carries no baseSalary.
func (c *RemoteHunt) jobFrom(card laneCard, facts detailFacts, listing string) (schema.Job, error) {
	title := facts.Title
	if title == "" {
		title = card.Title
	}
	company := facts.Company
	if company == "" {
		company = card.Company
	}
	var tags []string
	if facts.EmploymentType != "" {
		tags = []string{facts.EmploymentType}
	}
	// jobLocationType is the authority when the detail page carries it; otherwise the keyword
	// rule reads the lane card ("Romania (Remote)") and the description, as every other
	// collector does. Without it Location.Type stays empty and the scorer, which keys remote
	// handling off Type == "remote", treats a remote-board row as unlabelled.
	remote := facts.Remote
	if remote == nil {
		remote = utils.RemoteMVPRule(title, facts.Description, tags, card.LocationRaw)
	}
	job := schema.Job{
		Source:      SourceName,
		Title:       title,
		Company:     company,
		URL:         listing,
		ApplyURL:    card.ApplyURL,
		Description: facts.Description,
		PostedAt:    facts.PostedAt,
		Location:    c.locationOf(card, facts, remote),
		Tags:        tags,
		Position:    utils.InferPosition(title, facts.Description, tags),
	}
	if job.PostedAt.IsZero() {
		if t, ok := postedFromAge(c.now(), card.AgeText); ok {
			job.PostedAt = t
		}
	}
	if err := domainutils.AssignStableID(&job); err != nil {
		return schema.Job{}, err
	}
	return job, nil
}

// locationOf resolves the hiring scope from applicantLocationRequirements, falling back to
// the card's location text when the detail page carries no scope. remote is the flag jobFrom
// settled on, so an empty jobLocationType does not leave Location.Type blank.
func (c *RemoteHunt) locationOf(card laneCard, facts detailFacts, remote *bool) schema.Location {
	texts := facts.LocationTexts
	if len(texts) == 0 && card.LocationRaw != "" {
		texts = []string{card.LocationRaw}
	}
	countries, regions, raw := utils.ParseHiringScope(c.Countries, texts...)
	if raw == "" {
		raw = card.LocationRaw
	}
	countryCode := ""
	if len(countries) > 0 {
		countryCode = countries[0]
	}
	return utils.LocationFromParsed(remote, countryCode, countries, regions, raw, nil)
}

func (c *RemoteHunt) httpClient() *http.Client {
	if c != nil && c.HTTPClient != nil {
		return c.HTTPClient
	}
	return utils.NewHTTPClient()
}

func (c *RemoteHunt) now() time.Time {
	if c != nil && c.Now != nil {
		return c.Now().UTC()
	}
	return time.Now().UTC()
}

// maxPagesEffective clamps MaxPages to the MaxLanePages ceiling.
func (c *RemoteHunt) maxPagesEffective() int {
	if c == nil || c.MaxPages <= 0 || c.MaxPages > MaxLanePages {
		return MaxLanePages
	}
	return c.MaxPages
}

// pause waits InterRequestDelay, or returns early when ctx is done.
func (c *RemoteHunt) pause(ctx context.Context) error {
	if c == nil || c.InterRequestDelay <= 0 {
		return nil
	}
	t := time.NewTimer(c.InterRequestDelay)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
