package echojobs

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"github.com/andrewmysliuk/jobhound_core/internal/collectors/utils"
	"github.com/andrewmysliuk/jobhound_core/internal/domain/schema"
)

// ListingRow is one card on a lane page. A lane page carries 24 unique cards behind the free tier.
type ListingRow struct {
	// Path is the "/job/<slug>" href from the card title link.
	Path string
	// Company is the /company/<slug> link text.
	Company string
	// Title is the card heading text.
	Title string
	// LocationText is the card location chip ("Pune, India", "Remote · US-eligible", "Barcelona").
	LocationText string
	// SalaryText is the card salary chip when present ("$170k–$250k"), else empty.
	SalaryText string
	// AgeText is the relative age from the card footer ("2h ago", "3d ago").
	AgeText string
}

// ParseLaneHTML parses one lane page into listing rows, deduplicated by job path in card order.
func ParseLaneHTML(body []byte) ([]ListingRow, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("echojobs: lane html: %w", err)
	}
	var out []ListingRow
	seen := make(map[string]struct{})
	doc.Find(`h3 a[href^="/job/"]`).Each(func(_ int, a *goquery.Selection) {
		href, _ := a.Attr("href")
		href = strings.TrimSpace(href)
		if href == "" || href == "/job/" {
			return
		}
		if _, dup := seen[href]; dup {
			return
		}
		heading := a.Closest("h3")
		// The card body holds the company link, the chip row and the footer meta row.
		card := heading.Parent()
		row := ListingRow{
			Path:    href,
			Title:   strings.TrimSpace(a.Text()),
			Company: strings.TrimSpace(card.Find(`a[href^="/company/"]`).First().Text()),
			AgeText: ageTextFromCard(card),
		}
		row.LocationText, row.SalaryText = chipsFromCard(heading)
		if row.Title == "" || row.Company == "" {
			return
		}
		seen[href] = struct{}{}
		out = append(out, row)
	})
	return out, nil
}

// chipsFromCard reads the chip row that follows the card heading: an optional salary band
// ("$170k–$250k") and the location chip. Extra location chips are joined with ", ".
func chipsFromCard(heading *goquery.Selection) (locationText, salaryText string) {
	var locParts []string
	heading.Next().Find("span").Each(func(_ int, s *goquery.Selection) {
		text := strings.TrimSpace(s.Text())
		if text == "" {
			return
		}
		if isSalaryChip(text) {
			if salaryText == "" {
				salaryText = text
			}
			return
		}
		locParts = append(locParts, text)
	})
	return strings.Join(locParts, ", "), salaryText
}

// isSalaryChip reports whether a chip is a salary band rather than a location.
func isSalaryChip(text string) bool {
	for _, prefix := range []string{"$", "€", "£", "₹", "CHF", "SEK", "PLN", "USD", "EUR", "GBP"} {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}

// ageTextFromCard reads the relative age from the card footer ("· 2h ago" → "2h ago").
func ageTextFromCard(card *goquery.Selection) string {
	age := ""
	card.Find("span").EachWithBreak(func(_ int, s *goquery.Selection) bool {
		text := strings.TrimSpace(s.Text())
		if !strings.HasSuffix(text, "ago") {
			return true
		}
		age = strings.TrimSpace(strings.TrimPrefix(text, "·"))
		return false
	})
	return age
}

// KeepRow is the location prefilter, applied to listing rows before any detail fetch —
// this is what keeps rod loads and enrich cost down.
//
// A row is kept when its location text resolves to nothing, to a Remote / worldwide / Europe
// marker, or to a country inside allow. It is dropped only when it resolves to a country
// outside allow. allow holds ISO alpha-2 codes and comes from the collector's config field;
// an empty allow set keeps every row (collectors do not read profiles).
func KeepRow(countries *utils.CountryResolver, allow map[string]struct{}, row ListingRow) bool {
	if len(allow) == 0 {
		return true
	}
	text := strings.TrimSpace(row.LocationText)
	if text == "" {
		return true
	}
	codes, regions, _ := utils.ParseHiringScope(countries, text)
	for _, region := range regions {
		switch strings.ToUpper(strings.TrimSpace(region)) {
		case schema.RegionCodeWorldwide.String(), schema.RegionCodeEurope.String(),
			schema.RegionCodeEU.String(), schema.RegionCodeEMEA.String():
			return true
		}
	}
	if len(codes) == 0 {
		// No country resolved: an unlabelled city ("Barcelona"), a remote marker, or noise.
		return true
	}
	for _, code := range codes {
		if _, ok := allow[strings.ToUpper(strings.TrimSpace(code))]; ok {
			return true
		}
	}
	return false
}

// defaultAllowCountries is the collector's own target scope: the large EU tech / remote markets
// plus GB, UA and RO, the same shape builtin.normativeTerritories uses. Profiles never set this —
// collectors do not read profiles — so composition roots pass DefaultAllowCountries().
var defaultAllowCountries = []string{
	"DE", "NL", "PL", "FR", "ES", "IT", "IE", "SE", "BE", "AT",
	"CZ", "PT", "RO", "GR", "FI", "DK", "HU", "GB", "UA",
}

// DefaultAllowCountries is the prefilter allow set used when nothing overrides it.
func DefaultAllowCountries() map[string]struct{} {
	return AllowSet(defaultAllowCountries)
}

// AllowSet turns a config country list into the set KeepRow takes. Empty input means no filtering.
func AllowSet(codes []string) map[string]struct{} {
	if len(codes) == 0 {
		return nil
	}
	out := make(map[string]struct{}, len(codes))
	for _, code := range codes {
		code = strings.ToUpper(strings.TrimSpace(code))
		if code != "" {
			out[code] = struct{}{}
		}
	}
	return out
}
