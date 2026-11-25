package arbeitnow

import (
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/andrewmysliuk/jobhound_core/internal/collectors/utils"
	"github.com/andrewmysliuk/jobhound_core/internal/domain/schema"
	domainutils "github.com/andrewmysliuk/jobhound_core/internal/domain/utils"
)

// jobWire is one row of the job-board API data array.
type jobWire struct {
	Slug        string   `json:"slug"`
	CompanyName string   `json:"company_name"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Remote      bool     `json:"remote"`
	URL         string   `json:"url"`
	Tags        []string `json:"tags"`
	JobTypes    []string `json:"job_types"`
	Location    string   `json:"location"`
	CreatedAt   int64    `json:"created_at"`
}

// apiEnvelope is the job-board API response. meta carries no total and links.last is null,
// so paging stops on an empty Data instead of reading either.
type apiEnvelope struct {
	Data []jobWire `json:"data"`
}

// jobFromWire maps one list row to a Job. The apply URL and the ISO hiring country come
// from the detail page (see detail.go); the list response carries only a city string, which
// is resolved here as a fallback so a row still carries a scope when the job page has no
// addressCountry or detail fetching is off. Without it gate_location sees an empty
// Countries/Regions pair, returns nil, and the row passes every geo cut into paid enrich.
func jobFromWire(cr *utils.CountryResolver, w jobWire) (schema.Job, error) {
	listingURL, err := utils.CanonicalListingURL(strings.TrimSpace(w.URL))
	if err != nil {
		return schema.Job{}, fmt.Errorf("arbeitnow: listing URL for slug %q: %w", w.Slug, err)
	}
	title := strings.TrimSpace(w.Title)
	if title == "" {
		return schema.Job{}, fmt.Errorf("arbeitnow: empty title for %s", listingURL)
	}
	company := strings.TrimSpace(w.CompanyName)
	if company == "" {
		return schema.Job{}, fmt.Errorf("arbeitnow: empty company_name for %s", listingURL)
	}

	descPlain := PlainDescription(w.Description)
	tags := mergeTagsDedupe(w.Tags, w.JobTypes)
	city := strings.TrimSpace(w.Location)

	remote := w.Remote
	if !remote {
		if v := utils.RemoteMVPRule(title, descPlain, tags, city); v != nil {
			remote = *v
		}
	}

	var postedAt time.Time
	if w.CreatedAt > 0 {
		postedAt = time.Unix(w.CreatedAt, 0).UTC()
	}

	// A bare city ("Berlin") resolves to nothing; a labelled one ("München, Germany") and the
	// region markers do resolve, which is all this fallback is after.
	cityCountries, cityRegions, _ := utils.ParseHiringScope(cr, city)

	j := schema.Job{
		Source:      SourceName,
		Title:       title,
		Company:     company,
		URL:         listingURL,
		Description: descPlain,
		PostedAt:    postedAt,
		Location:    utils.LocationFromParsed(&remote, "", cityCountries, cityRegions, city, nil),
		Tags:        tags,
		Position:    utils.InferPosition(title, descPlain, tags),
	}
	if err := domainutils.AssignStableID(&j); err != nil {
		return schema.Job{}, err
	}
	return j, nil
}

// PlainDescription normalizes an arbeitnow description to one plain line.
//
// Escaping is inconsistent across pages: early pages carry double-escaped markup
// ("&lt;p&gt;…&amp;nbsp;"), later ones raw "<p>…". Unescaping first turns the former into
// real tags; StripHTMLToPlainText then removes tags and unescapes the remaining entities,
// so both styles end up as the same clean text. A raw-HTML description is unaffected by
// the extra unescape because it has no entity-encoded tags to decode.
func PlainDescription(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	return utils.StripHTMLToPlainText(html.UnescapeString(s))
}

func mergeTagsDedupe(groups ...[]string) []string {
	var out []string
	seen := make(map[string]struct{})
	for _, group := range groups {
		for _, s := range group {
			t := strings.TrimSpace(s)
			if t == "" {
				continue
			}
			k := strings.ToLower(t)
			if _, dup := seen[k]; dup {
				continue
			}
			seen[k] = struct{}{}
			out = append(out, t)
		}
	}
	return out
}
