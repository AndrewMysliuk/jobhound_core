// Package remotehunt implements the remotehunt.app job board collector.
//
// remotehunt.app is server-rendered HTML: plain net/http plus goquery, no browser.
// robots.txt disallows /api/, /*?_rsc= and /jobs? — so every lane is addressed as a
// path slug (/jobs/remote-golang-developer, /remote-jobs/romania/engineering) and this
// package never builds a query string.
package remotehunt

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// SourceName is the normative Job.Source value.
const SourceName = "remotehunt"

const (
	// SiteHost is the board host. remotehunt.com is a different site (it 301s to
	// weworkremotely.com onto paths that 404), so only this host is ever requested.
	SiteHost = "remotehunt.app"
	// SiteOrigin is the scheme + host every lane and detail path is resolved against.
	SiteOrigin = "https://" + SiteHost
)

// MaxLanePages is the hard page ceiling: /page/11 is a 404 and is never requested.
const MaxLanePages = 10

// DefaultLane is the lane Fetch uses when no lane slug is given.
const DefaultLane = "remote-jobs/romania/engineering"

// rolePathPrefix is the role lane shape: /jobs/remote-<role>.
const rolePathPrefix = "jobs/remote-"

// countryPathPrefix is the country lane shape: /remote-jobs/<country>[/<function>].
const countryPathPrefix = "remote-jobs/"

// laneSegmentRE is one lowercase slug segment of a lane path.
var laneSegmentRE = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// defaultAllowedLanes is the built-in lane allow-list. It mirrors the
// config/profiles children: remotehunt: list. There is no vue lane on this board.
var defaultAllowedLanes = []string{
	DefaultLane,
	"jobs/remote-typescript-developer",
	"jobs/remote-golang-developer",
	"jobs/remote-frontend-engineer",
	"jobs/remote-full-stack-engineer",
	"jobs/remote-backend-engineer",
}

// AllowedLanes returns a copy of the built-in lane allow-list.
func AllowedLanes() []string {
	return append([]string(nil), defaultAllowedLanes...)
}

// NormalizeLane lowercases a lane slug and trims surrounding space and slashes.
func NormalizeLane(lane string) string {
	return strings.Trim(strings.ToLower(strings.TrimSpace(lane)), "/")
}

// ValidateLane normalizes lane and checks it against allow (nil → AllowedLanes).
// An unknown slug is an error, so the collector never fetches a lane it was not told about.
func ValidateLane(lane string, allow []string) (string, error) {
	norm := NormalizeLane(lane)
	if norm == "" {
		return "", fmt.Errorf("remotehunt: empty lane slug")
	}
	if strings.ContainsAny(norm, "?#") {
		return "", fmt.Errorf("remotehunt: lane %q must be a path slug, not a query", lane)
	}
	if err := checkLaneShape(norm); err != nil {
		return "", err
	}
	if len(allow) == 0 {
		allow = defaultAllowedLanes
	}
	for _, candidate := range allow {
		if NormalizeLane(candidate) == norm {
			return norm, nil
		}
	}
	return "", fmt.Errorf("remotehunt: lane %q is not in the lane allow-list", lane)
}

// checkLaneShape accepts the two lane shapes this board serves and nothing else.
func checkLaneShape(norm string) error {
	switch {
	case strings.HasPrefix(norm, rolePathPrefix):
		role := strings.TrimPrefix(norm, rolePathPrefix)
		if !laneSegmentRE.MatchString(role) {
			return fmt.Errorf("remotehunt: role lane %q has a bad role slug", norm)
		}
		return nil
	case strings.HasPrefix(norm, countryPathPrefix):
		rest := strings.TrimPrefix(norm, countryPathPrefix)
		parts := strings.Split(rest, "/")
		if len(parts) < 1 || len(parts) > 2 {
			return fmt.Errorf("remotehunt: country lane %q must be <country>[/<function>]", norm)
		}
		for _, part := range parts {
			if !laneSegmentRE.MatchString(part) {
				return fmt.Errorf("remotehunt: country lane %q has a bad segment %q", norm, part)
			}
		}
		return nil
	default:
		return fmt.Errorf("remotehunt: lane %q is neither %s<role> nor %s<country>[/<function>]", norm, rolePathPrefix, countryPathPrefix)
	}
}

// LanePath returns the absolute path of a validated lane slug, without a page suffix.
func LanePath(lane string) string {
	return "/" + NormalizeLane(lane)
}

// LanePageURL builds the absolute URL of one lane page. page <= 1 is the lane root.
// page above MaxLanePages is an error: /page/11 is a 404 on this board.
func LanePageURL(lane string, page int) (string, error) {
	norm := NormalizeLane(lane)
	if norm == "" {
		return "", fmt.Errorf("remotehunt: empty lane slug")
	}
	if page > MaxLanePages {
		return "", fmt.Errorf("remotehunt: lane page %d is above the %d page ceiling", page, MaxLanePages)
	}
	if page <= 1 {
		return SiteOrigin + LanePath(norm), nil
	}
	return SiteOrigin + LanePath(norm) + "/page/" + strconv.Itoa(page), nil
}

// DetailURL resolves a /job/<slug> path read off a lane card.
func DetailURL(path string) (string, error) {
	p := strings.TrimSpace(path)
	if !strings.HasPrefix(p, "/job/") || len(p) <= len("/job/") {
		return "", fmt.Errorf("remotehunt: %q is not a /job/<slug> path", path)
	}
	if strings.ContainsAny(p, "?#") {
		return "", fmt.Errorf("remotehunt: detail path %q carries a query", path)
	}
	return SiteOrigin + p, nil
}
