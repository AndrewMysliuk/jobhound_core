package echojobs

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/andrewmysliuk/jobhound_core/internal/collectors/utils"
	"github.com/andrewmysliuk/jobhound_core/internal/domain/schema"
	domainutils "github.com/andrewmysliuk/jobhound_core/internal/domain/utils"
)

// JobDetail is the JobPosting ld+json of one /job/<slug> page.
type JobDetail struct {
	Title           string
	Company         string
	Description     string
	PostedAt        time.Time
	Tags            []string
	SalaryRaw       string
	Remote          *bool
	HiringCountries []string
	HiringRegions   []string
	HiringRaw       string
}

// ParseJobDetailHTML maps the JobPosting ld+json block of a detail page.
//
// addressCountry is a country name ("India"), not an ISO code, so the scope goes through
// utils.ParseHiringScope, which resolves names via CountryResolver.Alpha2ForName.
// baseSalary is optional: a missing block leaves SalaryRaw empty.
func ParseJobDetailHTML(html string, countries *utils.CountryResolver, rowLocation string) (JobDetail, error) {
	jp, err := utils.FirstJobPostingFromHTML(html, "echojobs")
	if err != nil {
		return JobDetail{}, err
	}
	out := JobDetail{
		Title:       strings.TrimSpace(jp.Title),
		Company:     strings.TrimSpace(jp.Company),
		Description: utils.StripHTMLToPlainText(jp.Description),
		PostedAt:    parsePostedAt(jp.DatePosted),
		Tags:        tagsFromSkills(jp.Skills),
		SalaryRaw:   salaryRawFromBaseSalary(jp.BaseSalary),
	}

	locStrings := append([]string(nil), utils.LocationStringsFromJSONLD(jp.ApplicantLocationRequirements)...)
	locStrings = append(locStrings, utils.LocationStringsFromJSONLD(jp.JobLocation)...)
	if hint := strings.TrimSpace(rowLocation); hint != "" {
		locStrings = append(locStrings, hint)
	}
	out.HiringCountries, out.HiringRegions, out.HiringRaw = utils.ParseHiringScope(countries, locStrings...)
	// The card location text is the better display raw when the lane supplied one.
	if hint := strings.TrimSpace(rowLocation); hint != "" {
		out.HiringRaw = hint
	}

	if strings.EqualFold(strings.TrimSpace(jp.JobLocationType), "TELECOMMUTE") {
		v := true
		out.Remote = &v
		if len(out.HiringCountries) == 0 && len(out.HiringRegions) == 0 {
			out.HiringRegions = []string{schema.RegionCodeWorldwide.String()}
		}
		return out, nil
	}
	out.Remote = utils.RemoteMVPRule(out.Title, out.Description, out.Tags, rowLocation)
	return out, nil
}

// JobFromDetail merges a listing row with its detail page into one schema.Job.
//
// URL is the echojobs job page. ApplyURL stays empty: the page has no employer apply link
// ("Sign in to apply"), the only outbound hrefs are sponsored /go/... ads, and
// hiringOrganization.sameAs is the company homepage, not a job link.
func JobFromDetail(row ListingRow, detail JobDetail) (schema.Job, error) {
	jobURL, err := JobDetailURL(row.Path)
	if err != nil {
		return schema.Job{}, err
	}
	canonURL, err := utils.CanonicalListingURL(jobURL)
	if err != nil {
		return schema.Job{}, fmt.Errorf("echojobs: canonical url %q: %w", jobURL, err)
	}
	title := firstNonEmpty(detail.Title, row.Title)
	company := firstNonEmpty(detail.Company, row.Company)
	if title == "" || company == "" {
		return schema.Job{}, fmt.Errorf("echojobs: %s has no title or company", row.Path)
	}
	countryCode := ""
	if len(detail.HiringCountries) > 0 {
		countryCode = detail.HiringCountries[0]
	}
	salaryRaw := detail.SalaryRaw
	if salaryRaw == "" {
		salaryRaw = strings.TrimSpace(row.SalaryText)
	}
	j := schema.Job{
		Source:      SourceName,
		Title:       title,
		Company:     company,
		URL:         canonURL,
		Description: detail.Description,
		PostedAt:    detail.PostedAt,
		Location: utils.LocationFromParsed(detail.Remote, countryCode,
			detail.HiringCountries, detail.HiringRegions, detail.HiringRaw, nil),
		SalaryRaw: salaryRaw,
		Tags:      detail.Tags,
		Position:  utils.InferPosition(title, detail.Description, detail.Tags),
	}
	if err := domainutils.AssignStableID(&j); err != nil {
		return schema.Job{}, err
	}
	return j, nil
}

func parsePostedAt(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// tagsFromSkills accepts the comma string echojobs emits ("Python, FastAPI, Vue.js")
// and, defensively, a JSON array of strings.
func tagsFromSkills(raw json.RawMessage) []string {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	var one string
	if err := json.Unmarshal(raw, &one); err == nil {
		return splitTags(one)
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err == nil {
		var out []string
		for _, s := range many {
			out = append(out, splitTags(s)...)
		}
		return out
	}
	return nil
}

func splitTags(s string) []string {
	var out []string
	seen := make(map[string]struct{})
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		key := strings.ToLower(part)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, part)
	}
	return out
}

// salaryRawFromBaseSalary formats an optional schema.org MonetaryAmount block.
// echojobs omits baseSalary on many pages; a missing or unreadable block yields "".
func salaryRawFromBaseSalary(raw json.RawMessage) string {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return ""
	}
	var wire struct {
		Currency string `json:"currency"`
		Value    struct {
			MinValue json.Number `json:"minValue"`
			MaxValue json.Number `json:"maxValue"`
			Value    json.Number `json:"value"`
			UnitText string      `json:"unitText"`
		} `json:"value"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return ""
	}
	lo := numberText(wire.Value.MinValue)
	hi := numberText(wire.Value.MaxValue)
	single := numberText(wire.Value.Value)
	var amount string
	switch {
	case lo != "" && hi != "":
		amount = lo + "–" + hi
	case lo != "":
		amount = lo
	case hi != "":
		amount = hi
	case single != "":
		amount = single
	default:
		return ""
	}
	parts := make([]string, 0, 3)
	if cur := strings.TrimSpace(wire.Currency); cur != "" {
		parts = append(parts, cur)
	}
	parts = append(parts, amount)
	if unit := strings.TrimSpace(wire.Value.UnitText); unit != "" {
		parts = append(parts, strings.ToUpper(unit))
	}
	return strings.Join(parts, " ")
}

func numberText(n json.Number) string {
	s := strings.TrimSpace(n.String())
	if s == "" {
		return ""
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f == 0 {
		return ""
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
