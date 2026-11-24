package remoteok

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/andrewmysliuk/jobhound_core/internal/collectors/utils"
	"github.com/andrewmysliuk/jobhound_core/internal/domain/schema"
	domainutils "github.com/andrewmysliuk/jobhound_core/internal/domain/utils"
)

// jobWire is one element of the Remote OK feed array past index 0.
// Fields the mapper does not need (company_logo, logo, original, verified) are omitted.
type jobWire struct {
	Slug        string       `json:"slug"`
	ID          string       `json:"id"`
	Epoch       int64        `json:"epoch"`
	Date        string       `json:"date"`
	Company     string       `json:"company"`
	Position    string       `json:"position"`
	Tags        []string     `json:"tags"`
	Description string       `json:"description"`
	Location    string       `json:"location"`
	SalaryMin   salaryAmount `json:"salary_min"`
	SalaryMax   salaryAmount `json:"salary_max"`
	URL         string       `json:"url"`
	ApplyURL    string       `json:"apply_url"`
}

// salaryAmount accepts a JSON number or string; null, junk and 0 all mean "unset",
// because the feed sends 0 for the ~98% of rows that carry no salary.
type salaryAmount struct {
	n *int64
}

func (s *salaryAmount) UnmarshalJSON(data []byte) error {
	s.n = nil
	data = bytes.TrimSpace(data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		return nil
	}
	var num float64
	if err := json.Unmarshal(data, &num); err != nil {
		var str string
		if err := json.Unmarshal(data, &str); err != nil {
			return nil
		}
		str = strings.TrimSpace(str)
		if str == "" {
			return nil
		}
		parsed, perr := strconv.ParseFloat(str, 64)
		if perr != nil {
			return nil
		}
		num = parsed
	}
	if num <= 0 {
		return nil
	}
	v := int64(num)
	s.n = &v
	return nil
}

func (s salaryAmount) value() *int64 { return s.n }

// salaryCurrency is the currency Remote OK quotes salary_min/salary_max in. The feed has
// no currency field; the board states USD, and SalaryRaw without a currency does not score.
const salaryCurrency = "USD"

func jobFromWire(cr *utils.CountryResolver, w jobWire) (schema.Job, error) {
	rawListing := strings.TrimSpace(w.URL)
	if rawListing == "" {
		return schema.Job{}, fmt.Errorf("remoteok: missing url for slug %q", strings.TrimSpace(w.Slug))
	}
	// Host arrives mixed-case ("remoteOK.com"); normalization lowercases it.
	listingURL, err := utils.CanonicalListingURL(rawListing)
	if err != nil {
		return schema.Job{}, fmt.Errorf("remoteok: listing URL %q: %w", rawListing, err)
	}

	title := strings.TrimSpace(w.Position)
	if title == "" {
		return schema.Job{}, fmt.Errorf("remoteok: empty position for %s", listingURL)
	}
	company := strings.TrimSpace(w.Company)
	if company == "" {
		return schema.Job{}, fmt.Errorf("remoteok: empty company for %s", listingURL)
	}

	var applyURL string
	if link := strings.TrimSpace(w.ApplyURL); link != "" {
		if u, aerr := utils.NormalizeApplyURL(link); aerr == nil {
			applyURL = u
		}
	}

	// description carries the same double-encoded UTF-8 as location (97 of 100 rows in the
	// measured feed: "world\u00e2\u0080\u0099s" for "world\u2019s", "\u00c3\u0082\u00c2\u00a0" for a
	// non-breaking space). The repair has to run on the raw HTML: the strip collapses that
	// non-breaking space, which splits the byte pair the repair needs, and then 93 of 100 rows
	// stay broken instead of 0.
	descPlain := utils.StripHTMLToPlainText(utils.RepairDoubleEncodedUTF8(w.Description))
	tags := normalizeTags(w.Tags)
	// Every Remote OK listing is remote and says so in its slug ("remote-<role>-<company>-<id>"),
	// which is why the slug joins the location string as a hint for the keyword rule.
	remote := utils.RemoteMVPRule(title, descPlain, tags, w.Location, w.Slug)

	// location is a ready-made enum ("US Only", "Europe", "EMEA", …) that arrives
	// double-encoded for non-ASCII values ("MÃ¼nchen"); repair before resolving it.
	loc := strings.TrimSpace(utils.RepairDoubleEncodedUTF8(w.Location))
	hiringCountries, hiringRegions, hiringRaw := utils.ParseHiringScope(cr, loc)

	j := schema.Job{
		Source:      SourceName,
		Title:       title,
		Company:     company,
		URL:         listingURL,
		ApplyURL:    applyURL,
		Description: descPlain,
		PostedAt:    postedAtFromEpoch(w.Epoch),
		Location:    utils.LocationFromParsed(remote, "", hiringCountries, hiringRegions, hiringRaw, nil),
		SalaryRaw:   formatSalaryRaw(w.SalaryMin.value(), w.SalaryMax.value()),
		Tags:        tags,
		Position:    utils.InferPosition(title, descPlain, tags),
	}
	if err := domainutils.AssignStableID(&j); err != nil {
		return schema.Job{}, err
	}
	return j, nil
}

func postedAtFromEpoch(sec int64) time.Time {
	if sec <= 0 {
		return time.Time{}
	}
	return time.Unix(sec, 0).UTC()
}

func normalizeTags(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	var out []string
	seen := make(map[string]struct{}, len(in))
	for _, t := range in {
		t = strings.TrimSpace(t)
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
	return out
}

// formatSalaryRaw renders the pair only when the feed carries one; an absent or zero
// bound contributes nothing, so a salary-less row gets "" and never "0".
func formatSalaryRaw(min, max *int64) string {
	switch {
	case min == nil && max == nil:
		return ""
	case min != nil && max != nil && *min != *max:
		return fmt.Sprintf("%d-%d %s", *min, *max, salaryCurrency)
	case min != nil:
		return fmt.Sprintf("%d %s", *min, salaryCurrency)
	default:
		return fmt.Sprintf("%d %s", *max, salaryCurrency)
	}
}
