package arbeitnow

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/andrewmysliuk/jobhound_core/internal/collectors/utils"
	"github.com/andrewmysliuk/jobhound_core/internal/domain/schema"
)

// applyTrackingParams are the query parameters arbeitnow adds to the employer ATS link.
var applyTrackingParams = []string{"utm_source", "utm_medium", "utm_campaign", "utm_term", "utm_content", "ref"}

// detailFacts is what the job page's ld+json adds to a list row.
type detailFacts struct {
	// CountryCode is jobLocation.address.addressCountry. On this board it is already an
	// ISO alpha-2 code ("DE"), which is why no city→country table is needed.
	CountryCode    string
	PostedAt       time.Time
	ValidThrough   time.Time
	EmploymentType string
}

// ParseDetailHTML reads the @graph → JobPosting ld+json block of a job page.
func ParseDetailHTML(body string) (detailFacts, error) {
	jp, err := utils.FirstJobPostingFromHTML(body, SourceName)
	if err != nil {
		return detailFacts{}, err
	}
	out := detailFacts{
		CountryCode:    addressCountryFromJSONLD(jp.JobLocation),
		PostedAt:       parseJSONLDTime(jp.DatePosted),
		ValidThrough:   parseJSONLDTime(jp.ValidThrough),
		EmploymentType: firstJSONLDString(jp.EmploymentType),
	}
	return out, nil
}

// fetchDetail GETs the job page and parses its JobPosting block.
// ok is false when the listing is gone (410) or the page carries no JobPosting:
// that drops the row and leaves the run going.
func (c *Arbeitnow) fetchDetail(ctx context.Context, client *http.Client, jobURL string) (detailFacts, bool, error) {
	raw := strings.TrimSpace(jobURL)
	if raw == "" {
		return detailFacts{}, false, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, http.NoBody)
	if err != nil {
		return detailFacts{}, false, err
	}
	req.Header.Set("Accept", "text/html")
	utils.SetCollectorUserAgent(req)

	resp, err := client.Do(req)
	if err != nil {
		return detailFacts{}, false, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return detailFacts{}, false, err
	}
	if err := c.pause(ctx); err != nil {
		return detailFacts{}, false, err
	}
	switch {
	case resp.StatusCode == http.StatusGone, resp.StatusCode == http.StatusNotFound:
		// Listings expire fast; an expired slug from the same crawl is not an error.
		return detailFacts{}, false, nil
	case resp.StatusCode == http.StatusTooManyRequests:
		return detailFacts{}, false, fmt.Errorf(
			"arbeitnow: HTTP 429 Too Many Requests on %s; the board publishes x-ratelimit-limit: %d, raise InterRequestDelay (currently %s)",
			raw, RateLimitPerMinute, c.interRequestDelay())
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return detailFacts{}, false, nil
	}
	facts, err := ParseDetailHTML(string(body))
	if err != nil {
		return detailFacts{}, false, nil
	}
	return facts, true, nil
}

// fetchApplyURL GETs {job_url}/apply without following redirects: the board answers 302 to
// the employer ATS (e.g. https://job-boards.greenhouse.io/...). The Location header loses its
// utm_source / ref parameters and goes through utils.NormalizeApplyURL.
// ok is false when the endpoint does not redirect, which drops the row without failing the run.
func (c *Arbeitnow) fetchApplyURL(ctx context.Context, client *http.Client, jobURL string) (string, bool, error) {
	raw := strings.TrimSpace(jobURL)
	if raw == "" {
		return "", false, nil
	}
	applyURL := strings.TrimSuffix(raw, "/") + "/apply"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, applyURL, http.NoBody)
	if err != nil {
		return "", false, err
	}
	req.Header.Set("Accept", "text/html")
	utils.SetCollectorUserAgent(req)

	resp, err := client.Do(req)
	if err != nil {
		return "", false, err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)
	if err := c.pause(ctx); err != nil {
		return "", false, err
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return "", false, fmt.Errorf(
			"arbeitnow: HTTP 429 Too Many Requests on %s; the board publishes x-ratelimit-limit: %d, raise InterRequestDelay (currently %s)",
			applyURL, RateLimitPerMinute, c.interRequestDelay())
	}
	if resp.StatusCode < 300 || resp.StatusCode >= 400 {
		return "", false, nil
	}
	loc := strings.TrimSpace(resp.Header.Get("Location"))
	if loc == "" {
		return "", false, nil
	}
	if resp.Request != nil && resp.Request.URL != nil {
		if abs, err := resp.Request.URL.Parse(loc); err == nil {
			loc = abs.String()
		}
	}
	cleaned, err := StripApplyTracking(loc)
	if err != nil {
		return "", false, nil
	}
	normalized, err := utils.NormalizeApplyURL(cleaned)
	if err != nil {
		return "", false, nil
	}
	return normalized, true, nil
}

// StripApplyTracking removes the arbeitnow attribution parameters from an ATS apply link.
func StripApplyTracking(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", err
	}
	q := u.Query()
	if len(q) == 0 {
		return u.String(), nil
	}
	for _, key := range applyTrackingParams {
		q.Del(key)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// mergeDetail folds the job page facts and the apply redirect into a list-row job.
// The detail's ISO country leads Location.Countries and the scope the city resolved to on
// the list row is kept behind it, so a job page without addressCountry does not erase it.
// Raw keeps the city so the scorer still sees the posted place.
func mergeDetail(j *schema.Job, facts detailFacts, applyURL string) {
	if j == nil {
		return
	}
	if applyURL != "" {
		j.ApplyURL = applyURL
	}
	if !facts.PostedAt.IsZero() {
		j.PostedAt = facts.PostedAt
	}
	if facts.EmploymentType != "" {
		j.Tags = mergeTagsDedupe(j.Tags, []string{facts.EmploymentType})
	}
	j.Location = utils.LocationFromParsed(remotePtr(j.Location.Type), facts.CountryCode,
		j.Location.Countries, j.Location.Regions, j.Location.Raw, nil)
}

func remotePtr(locationType string) *bool {
	switch locationType {
	case schema.LocationRemote:
		v := true
		return &v
	case schema.LocationOffice:
		v := false
		return &v
	default:
		return nil
	}
}

// addressCountryFromJSONLD reads jobLocation.address.addressCountry, which this board emits
// as an ISO alpha-2 code. jobLocation may be a single Place or an array of them.
func addressCountryFromJSONLD(raw json.RawMessage) string {
	raw = json.RawMessage(strings.TrimSpace(string(raw)))
	if len(raw) == 0 {
		return ""
	}
	switch raw[0] {
	case '[':
		var blocks []json.RawMessage
		if err := json.Unmarshal(raw, &blocks); err != nil {
			return ""
		}
		for _, block := range blocks {
			if code := addressCountryFromJSONLD(block); code != "" {
				return code
			}
		}
	case '{':
		var place struct {
			Address struct {
				AddressCountry json.RawMessage `json:"addressCountry"`
			} `json:"address"`
		}
		if err := json.Unmarshal(raw, &place); err != nil {
			return ""
		}
		return normalizeCountryCode(firstJSONLDString(place.Address.AddressCountry))
	}
	return ""
}

// normalizeCountryCode keeps a two-letter ISO code; anything else is dropped rather than
// guessed, so a country name never lands in Location.Countries as if it were a code.
func normalizeCountryCode(s string) string {
	s = strings.TrimSpace(s)
	if len(s) != 2 {
		return ""
	}
	for _, r := range s {
		if r < 'A' || (r > 'Z' && r < 'a') || r > 'z' {
			return ""
		}
	}
	return strings.ToUpper(s)
}

// firstJSONLDString reads a JSON-LD value that boards emit either as a string or as an array
// of strings (employmentType, addressCountry).
func firstJSONLDString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strings.TrimSpace(s)
	}
	var arr []string
	if err := json.Unmarshal(raw, &arr); err == nil {
		for _, v := range arr {
			if v = strings.TrimSpace(v); v != "" {
				return v
			}
		}
	}
	return ""
}

func parseJSONLDTime(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// noRedirectClient clones base's transport and timeout but stops at the first response, so
// the apply endpoint's 302 can be read instead of followed into the employer ATS.
func noRedirectClient(base *http.Client) *http.Client {
	c := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	if base != nil {
		c.Transport = base.Transport
		c.Timeout = base.Timeout
		c.Jar = base.Jar
	}
	return c
}
