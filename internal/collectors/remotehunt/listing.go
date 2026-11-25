package remotehunt

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"

	"github.com/andrewmysliuk/jobhound_core/internal/collectors/utils"
)

// trackingParams are the query keys remotehunt appends to an outbound apply link.
// gh_src is the Greenhouse-specific one.
var trackingParams = []string{"ref", "utm_source", "gh_src"}

// cardMetaSep is the separator remotehunt puts between card meta fields.
const cardMetaSep = "·"

// agoRE matches the relative age of a card: "6d ago", "11d ago", "2 days ago".
var agoRE = regexp.MustCompile(`(?i)^(\d+)\s*(s|sec|second|m|min|minute|h|hr|hour|d|day|w|week|mo|month|y|year)s?\s+ago$`)

// laneCard is one <article> on a lane page.
type laneCard struct {
	Title       string
	DetailPath  string
	Company     string
	LocationRaw string
	AgeText     string
	ApplyURL    string
}

// lanePage is one parsed lane page.
type lanePage struct {
	Cards []laneCard
	// ItemListCount is the ld+json ItemList length; 0 when the page carries no ItemList.
	ItemListCount int
	// HasNext is true when the pagination nav offers rel="next".
	HasNext bool
}

// parseLanePage parses one lane page: its <article> cards, its ld+json ItemList and
// whether a next page exists. A card count that disagrees with the ItemList length is a
// labelled error rather than a silently short page.
func parseLanePage(body []byte, pageURL string) (lanePage, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return lanePage{}, fmt.Errorf("remotehunt: lane %s: html: %w", pageURL, err)
	}
	var out lanePage
	doc.Find("article").Each(func(_ int, art *goquery.Selection) {
		card, ok := cardFromArticle(art)
		if !ok {
			return
		}
		out.Cards = append(out.Cards, card)
	})
	count, err := itemListCount(doc)
	if err != nil {
		return lanePage{}, fmt.Errorf("remotehunt: lane %s: %w", pageURL, err)
	}
	out.ItemListCount = count
	if count > 0 && count != len(out.Cards) {
		return lanePage{}, fmt.Errorf("remotehunt: lane %s: parsed %d cards but ld+json ItemList lists %d", pageURL, len(out.Cards), count)
	}
	out.HasNext = doc.Find(`a[rel~="next"]`).Length() > 0
	return out, nil
}

// cardTitleLinkSelector matches the card title link under either heading level this board
// uses. A country lane (/remote-jobs/<country>) titles its cards with h2; a role lane
// (/jobs/remote-<role>) spends h2 on its group headings ("Can hire you in Romania · 43")
// and demotes the card titles to h3. Matching only h2 parsed 0 cards on every role lane.
const cardTitleLinkSelector = `h2 > a[href^="/job/"], h3 > a[href^="/job/"]`

// cardFromArticle reads one lane card. A card without a /job/ link or a title is skipped.
func cardFromArticle(art *goquery.Selection) (laneCard, bool) {
	link := art.Find(cardTitleLinkSelector).First()
	if link.Length() == 0 {
		return laneCard{}, false
	}
	href, ok := link.Attr("href")
	if !ok {
		return laneCard{}, false
	}
	path := strings.TrimSpace(href)
	title := utils.NormalizePlainText(link.Text())
	if title == "" || path == "" {
		return laneCard{}, false
	}
	// The company name is the <p> right after the title heading, whatever its level.
	card := laneCard{
		Title:      title,
		DetailPath: path,
		Company:    utils.NormalizePlainText(link.Parent().NextFiltered("p").First().Text()),
	}
	card.LocationRaw, card.AgeText = splitCardMeta(art.Find(`p[data-testid="card-meta"]`).First().Text())
	card.ApplyURL = applyURLFromArticle(art)
	return card, true
}

// splitCardMeta splits "Romania (Remote) · 6d ago · New" into its location text and its age text.
// The trailing "New" badge and any field that is neither is ignored.
func splitCardMeta(raw string) (locationRaw, ageText string) {
	meta := utils.NormalizePlainText(raw)
	if meta == "" {
		return "", ""
	}
	parts := strings.Split(meta, cardMetaSep)
	for i, part := range parts {
		part = utils.NormalizePlainText(part)
		if part == "" {
			continue
		}
		if i == 0 {
			locationRaw = part
			continue
		}
		if ageText == "" && isAgeText(part) {
			ageText = part
		}
	}
	return locationRaw, ageText
}

func isAgeText(part string) bool {
	if strings.EqualFold(part, "today") || strings.EqualFold(part, "yesterday") {
		return true
	}
	return agoRE.MatchString(part)
}

// postedFromAge turns a card age text into an absolute instant.
func postedFromAge(now time.Time, ageText string) (time.Time, bool) {
	text := utils.NormalizePlainText(ageText)
	if text == "" {
		return time.Time{}, false
	}
	now = now.UTC()
	if strings.EqualFold(text, "today") {
		return now, true
	}
	if strings.EqualFold(text, "yesterday") {
		return now.Add(-24 * time.Hour), true
	}
	m := agoRE.FindStringSubmatch(text)
	if len(m) != 3 {
		return time.Time{}, false
	}
	var n int
	if _, err := fmt.Sscanf(m[1], "%d", &n); err != nil || n <= 0 {
		return time.Time{}, false
	}
	var unit time.Duration
	switch strings.ToLower(m[2]) {
	case "s", "sec", "second":
		unit = time.Second
	case "m", "min", "minute":
		unit = time.Minute
	case "h", "hr", "hour":
		unit = time.Hour
	case "d", "day":
		unit = 24 * time.Hour
	case "w", "week":
		unit = 7 * 24 * time.Hour
	case "mo", "month":
		unit = 30 * 24 * time.Hour
	case "y", "year":
		unit = 365 * 24 * time.Hour
	default:
		return time.Time{}, false
	}
	return now.Add(-time.Duration(n) * unit), true
}

// applyURLFromArticle returns the card's outbound apply link. Every rel="nofollow" link
// that leaves remotehunt.app counts, whatever the host: the ATS host list is a test
// fixture set, never a filter.
func applyURLFromArticle(art *goquery.Selection) string {
	var out string
	art.Find(`a[rel~="nofollow"]`).EachWithBreak(func(_ int, a *goquery.Selection) bool {
		href, ok := a.Attr("href")
		if !ok {
			return true
		}
		cleaned, ok := cleanApplyURL(href)
		if !ok {
			return true
		}
		out = cleaned
		return false
	})
	return out
}

// cleanApplyURL strips remotehunt tracking params and normalizes the link.
// A relative link or one that points back at remotehunt.app is not an apply URL.
func cleanApplyURL(href string) (string, bool) {
	raw := strings.TrimSpace(href)
	if raw == "" {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || host == SiteHost || strings.HasSuffix(host, "."+SiteHost) {
		return "", false
	}
	q := u.Query()
	for _, key := range trackingParams {
		q.Del(key)
	}
	u.RawQuery = q.Encode()
	u.Fragment = ""
	normalized, err := utils.NormalizeApplyURL(u.String())
	if err != nil || normalized == "" {
		return "", false
	}
	return normalized, true
}

// itemListCount reads the lane page's single ld+json @graph and returns its ItemList length.
// 0 means the page carries no ItemList.
func itemListCount(doc *goquery.Document) (int, error) {
	count := 0
	var decodeErr error
	doc.Find(`script[type="application/ld+json"]`).EachWithBreak(func(_ int, s *goquery.Selection) bool {
		raw := strings.TrimSpace(s.Text())
		if raw == "" {
			return true
		}
		n, err := itemListCountFromJSON([]byte(raw))
		if err != nil {
			decodeErr = err
			return false
		}
		if n > 0 {
			count = n
			return false
		}
		return true
	})
	if decodeErr != nil {
		return 0, fmt.Errorf("ld+json: %w", decodeErr)
	}
	return count, nil
}

type itemListWire struct {
	Type            string `json:"@type"`
	ItemListElement []struct {
		Type string `json:"@type"`
		URL  string `json:"url"`
		Name string `json:"name"`
	} `json:"itemListElement"`
	Graph []json.RawMessage `json:"@graph"`
}

func itemListCountFromJSON(raw []byte) (int, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return 0, nil
	}
	if raw[0] == '[' {
		var blocks []json.RawMessage
		if err := json.Unmarshal(raw, &blocks); err != nil {
			return 0, err
		}
		for _, block := range blocks {
			n, err := itemListCountFromJSON(block)
			if err != nil {
				return 0, err
			}
			if n > 0 {
				return n, nil
			}
		}
		return 0, nil
	}
	var wire itemListWire
	if err := json.Unmarshal(raw, &wire); err != nil {
		return 0, err
	}
	if strings.EqualFold(strings.TrimSpace(wire.Type), "ItemList") {
		return len(wire.ItemListElement), nil
	}
	for _, block := range wire.Graph {
		n, err := itemListCountFromJSON(block)
		if err != nil {
			return 0, err
		}
		if n > 0 {
			return n, nil
		}
	}
	return 0, nil
}
