// Package echojobs implements the echojobs.io collector over the free SEO lane pages.
//
// Plain HTTP is impossible: every path (robots.txt included) answers HTTP 429 with a
// "Vercel Security Checkpoint" WASM challenge, so documents are loaded through
// browserfetch (rod), the Tier-3 transport Built In and Golang Cafe already use.
// robots.txt allows /jobs, /job/, the category pages and the sitemaps; it disallows
// /api, /_next/data/, /go/, /auth and /admin, which this collector never requests.
package echojobs

import (
	"fmt"
	"net/url"
	"strings"
)

// SourceName is the normative Job.Source value.
const SourceName = "echojobs"

// SiteOrigin is the board host. Only lane pages and /job/<slug> detail pages are requested.
const SiteOrigin = "https://echojobs.io"

// DefaultLane is the lane Fetch uses when no query (lane slug) is given.
const DefaultLane = "vue-jobs"

// roleLanes are the role / stack lane slugs from /sitemap-categories.xml.
var roleLanes = []string{
	"aws-jobs", "azure-jobs", "backend-engineer-jobs", "cloud-engineer-jobs",
	"data-engineer-jobs", "data-scientist-jobs", "devops-engineer-jobs", "devops-jobs",
	"docker-jobs", "engineering-manager-jobs", "frontend-engineer-jobs", "fullstack-engineer-jobs",
	"gcp-jobs", "golang-jobs", "ios-engineer-jobs", "java-jobs",
	"javascript-jobs", "kubernetes-jobs", "machine-learning-engineer-jobs", "machine-learning-jobs",
	"mobile-engineer-jobs", "nodejs-jobs", "product-designer-jobs", "product-manager-jobs",
	"python-jobs", "qa-engineer-jobs", "react-jobs", "ruby-jobs",
	"rust-jobs", "security-engineer-jobs", "senior-backend-engineer-jobs", "senior-software-engineer-jobs",
	"site-reliability-engineer-jobs", "software-engineer-jobs", "sql-jobs", "terraform-jobs",
	"typescript-jobs", "vue-jobs",
}

// countryLanes are the location lane slugs from /sitemap-categories.xml ("software-jobs-in-<place>").
// Most are US states and cities; the EU ones the profile uses are software-jobs-in-germany,
// -netherlands, -united-kingdom, -france, -ireland, -spain and -poland. There is no Romania lane.
var countryLanes = []string{
	"software-jobs-in-alabama", "software-jobs-in-alaska", "software-jobs-in-arizona", "software-jobs-in-arkansas",
	"software-jobs-in-austin", "software-jobs-in-australia", "software-jobs-in-boston", "software-jobs-in-brazil",
	"software-jobs-in-california", "software-jobs-in-canada", "software-jobs-in-chicago", "software-jobs-in-colorado",
	"software-jobs-in-connecticut", "software-jobs-in-delaware", "software-jobs-in-denver", "software-jobs-in-florida",
	"software-jobs-in-france", "software-jobs-in-georgia", "software-jobs-in-germany", "software-jobs-in-hawaii",
	"software-jobs-in-idaho", "software-jobs-in-illinois", "software-jobs-in-india", "software-jobs-in-indiana",
	"software-jobs-in-iowa", "software-jobs-in-ireland", "software-jobs-in-kansas", "software-jobs-in-kentucky",
	"software-jobs-in-los-angeles", "software-jobs-in-louisiana", "software-jobs-in-maine", "software-jobs-in-maryland",
	"software-jobs-in-massachusetts", "software-jobs-in-michigan", "software-jobs-in-minnesota", "software-jobs-in-mississippi",
	"software-jobs-in-missouri", "software-jobs-in-montana", "software-jobs-in-nebraska", "software-jobs-in-netherlands",
	"software-jobs-in-nevada", "software-jobs-in-new-hampshire", "software-jobs-in-new-jersey", "software-jobs-in-new-mexico",
	"software-jobs-in-new-york", "software-jobs-in-new-york-city", "software-jobs-in-north-carolina", "software-jobs-in-north-dakota",
	"software-jobs-in-ohio", "software-jobs-in-oklahoma", "software-jobs-in-oregon", "software-jobs-in-pennsylvania",
	"software-jobs-in-poland", "software-jobs-in-rhode-island", "software-jobs-in-san-francisco", "software-jobs-in-seattle",
	"software-jobs-in-singapore", "software-jobs-in-south-carolina", "software-jobs-in-south-dakota", "software-jobs-in-spain",
	"software-jobs-in-tennessee", "software-jobs-in-texas", "software-jobs-in-united-kingdom", "software-jobs-in-united-states",
	"software-jobs-in-utah", "software-jobs-in-vermont", "software-jobs-in-virginia", "software-jobs-in-washington",
	"software-jobs-in-washington-dc", "software-jobs-in-west-virginia", "software-jobs-in-wisconsin", "software-jobs-in-wyoming",
}

// knownLanes is the allow-list used to validate profile children: slugs.
var knownLanes = func() map[string]struct{} {
	m := make(map[string]struct{}, len(roleLanes)+len(countryLanes))
	for _, s := range roleLanes {
		m[s] = struct{}{}
	}
	for _, s := range countryLanes {
		m[s] = struct{}{}
	}
	return m
}()

// KnownLanes returns the allow-listed lane slugs (role / stack lanes first, then location lanes).
func KnownLanes() []string {
	out := make([]string, 0, len(roleLanes)+len(countryLanes))
	out = append(out, roleLanes...)
	out = append(out, countryLanes...)
	return out
}

// NormalizeLane trims a profile children: slug and checks it against the allow-list.
// An unknown slug is a labelled error, never a silent empty fetch.
func NormalizeLane(raw string) (string, error) {
	slug := strings.ToLower(strings.Trim(strings.TrimSpace(raw), "/"))
	if slug == "" {
		return "", fmt.Errorf("echojobs: empty lane slug")
	}
	if _, ok := knownLanes[slug]; !ok {
		return "", fmt.Errorf("echojobs: unknown lane slug %q", slug)
	}
	return slug, nil
}

// LaneURL is the free page-1 URL for one lane slug.
// There is no pagination: ?page=2 is a paywall panel with zero cards, so it is never requested.
func LaneURL(slug string) string {
	return SiteOrigin + "/" + url.PathEscape(slug)
}

// JobDetailURL turns a listing href ("/job/<slug>") or a bare job slug into the detail page URL.
func JobDetailURL(path string) (string, error) {
	p := strings.TrimSpace(path)
	if p == "" {
		return "", fmt.Errorf("echojobs: empty job path")
	}
	p = strings.TrimPrefix(p, SiteOrigin)
	p = strings.Trim(p, "/")
	p = strings.TrimPrefix(p, "job/")
	if p == "" || strings.ContainsAny(p, `/\?#`) || strings.Contains(p, "..") {
		return "", fmt.Errorf("echojobs: bad job path %q", path)
	}
	return SiteOrigin + "/job/" + url.PathEscape(p), nil
}
