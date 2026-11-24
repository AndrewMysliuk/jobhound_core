package remotehunt

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/andrewmysliuk/jobhound_core/internal/collectors/utils"
)

// detailDateLayout is the date-only datePosted this board emits ("2026-11-23").
const detailDateLayout = "2006-01-02"

// detailFacts are the JobPosting ld+json facts of one /job/<slug> page.
// There is no ApplyURL here on purpose: the apply link comes only from the lane card.
// jobLocation and baseSalary are null on this source, so SalaryRaw stays empty.
type detailFacts struct {
	Title          string
	Company        string
	Description    string
	EmploymentType string
	PostedAt       time.Time
	Remote         *bool
	LocationTexts  []string
}

// parseDetailHTML maps the page's JobPosting ld+json onto detailFacts.
func parseDetailHTML(page string) (detailFacts, error) {
	jp, err := utils.FirstJobPostingFromHTML(page, "remotehunt")
	if err != nil {
		return detailFacts{}, err
	}
	out := detailFacts{
		Title:          utils.NormalizePlainText(jp.Title),
		Company:        utils.NormalizePlainText(jp.Company),
		Description:    utils.StripHTMLToPlainText(jp.Description),
		EmploymentType: employmentTypeText(jp.EmploymentType),
	}
	if t, ok := parseDatePosted(jp.DatePosted); ok {
		out.PostedAt = t
	}
	if strings.EqualFold(strings.TrimSpace(jp.JobLocationType), "TELECOMMUTE") {
		remote := true
		out.Remote = &remote
	}
	texts := append([]string(nil), utils.LocationStringsFromJSONLD(jp.ApplicantLocationRequirements)...)
	texts = append(texts, utils.LocationStringsFromJSONLD(jp.JobLocation)...)
	out.LocationTexts = texts
	return out, nil
}

// parseDatePosted accepts the date-only form this board uses and RFC3339 as a fallback.
func parseDatePosted(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{detailDateLayout, time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// employmentTypeText flattens a string or string array employmentType.
func employmentTypeText(raw json.RawMessage) string {
	if len(bytes.TrimSpace(raw)) == 0 {
		return ""
	}
	var one string
	if err := json.Unmarshal(raw, &one); err == nil {
		return utils.NormalizePlainText(one)
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err == nil {
		var parts []string
		for _, v := range many {
			if v = utils.NormalizePlainText(v); v != "" {
				parts = append(parts, v)
			}
		}
		return strings.Join(parts, ", ")
	}
	return ""
}

// fetchDetail GETs one /job/<slug> page and parses it.
// The caller drops the row when this fails: a dead detail page must not fail the lane.
func (c *RemoteHunt) fetchDetail(ctx context.Context, client *http.Client, detailURL string) (detailFacts, error) {
	body, err := c.get(ctx, client, detailURL)
	if err != nil {
		return detailFacts{}, err
	}
	facts, err := parseDetailHTML(string(body))
	if err != nil {
		return detailFacts{}, fmt.Errorf("remotehunt: detail %s: %w", detailURL, err)
	}
	return facts, nil
}

// get performs one GET and applies the inter-request delay afterwards.
func (c *RemoteHunt) get(ctx context.Context, client *http.Client, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, http.NoBody)
	if err != nil {
		return nil, err
	}
	utils.SetCollectorUserAgent(req)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("remotehunt: GET %s: %w", rawURL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("remotehunt: GET %s: %w", rawURL, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("remotehunt: GET %s: HTTP %s", rawURL, resp.Status)
	}
	if err := c.pause(ctx); err != nil {
		return nil, err
	}
	return body, nil
}
