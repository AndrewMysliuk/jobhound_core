package remotehunt

import (
	"context"
	_ "embed"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/andrewmysliuk/jobhound_core/internal/collectors/utils"
	"github.com/andrewmysliuk/jobhound_core/internal/domain/schema"
)

//go:embed testdata/lane.html
var laneHTML string

//go:embed testdata/detail.html
var detailHTML string

//go:embed testdata/role_lane.html
var roleLaneHTML string

// fixtureDetailPath is the /job/ slug testdata/detail.html was saved from (card 1 of the lane).
const fixtureDetailPath = "/job/interview-engineering-interview-engineer-romania-265fddbb-74db-48b8-aa44-0a06339153c2"

// fixtureNoApplyPath is the one lane card saved without an outbound apply link.
const fixtureNoApplyPath = "/job/elastic-principal-software-engineer-search-infra-elasticsearch-61d49ff4-8274-4966-9efa-9ab7dfce8509"

const lanePath = "/" + DefaultLane

// roleLane is the role lane testdata/role_lane.html was saved from. Its cards are titled
// with h3, not h2, because the page spends h2 on its reader group headings.
const roleLane = "jobs/remote-backend-engineer"

const roleLanePath = "/" + roleLane

func testCountriesResolver(t *testing.T) *utils.CountryResolver {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
	f, err := os.Open(filepath.Join(repoRoot, "data", "countries.json"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.Close() })
	r, err := utils.LoadCountryResolver(f)
	require.NoError(t, err)
	return r
}

func TestParseLanePage_cardsItemListAndApplyURLs(t *testing.T) {
	page, err := parseLanePage([]byte(laneHTML), SiteOrigin+lanePath)
	require.NoError(t, err)
	require.Len(t, page.Cards, 30)
	require.Equal(t, 30, page.ItemListCount)
	require.True(t, page.HasNext)

	first := page.Cards[0]
	require.Equal(t, "Interview Engineer (Romania)", first.Title)
	require.Equal(t, fixtureDetailPath, first.DetailPath)
	require.Equal(t, "Interview Engineering", first.Company)
	require.Equal(t, "Remote (Romania)", first.LocationRaw)
	require.Equal(t, "Today", first.AgeText)
	// ref, utm_source and the Greenhouse gh_src are gone.
	require.Equal(t, "https://job-boards.greenhouse.io/interviewengineering/jobs/8960587002", first.ApplyURL)

	var noApply int
	hosts := map[string]int{}
	for _, card := range page.Cards {
		require.NotEmpty(t, card.Title)
		require.True(t, strings.HasPrefix(card.DetailPath, "/job/"), card.DetailPath)
		require.NotEmpty(t, card.Company)
		if card.ApplyURL == "" {
			noApply++
			require.Equal(t, fixtureNoApplyPath, card.DetailPath)
			continue
		}
		require.NotContains(t, card.ApplyURL, "ref=")
		require.NotContains(t, card.ApplyURL, "utm_source")
		require.NotContains(t, card.ApplyURL, "gh_src")
		require.NotContains(t, card.ApplyURL, SiteHost)
		u, err := url.Parse(card.ApplyURL)
		require.NoError(t, err)
		hosts[strings.ToLower(u.Hostname())]++
	}
	require.Equal(t, 1, noApply)
	// The confirmed ATS hosts are a fixture set, not a filter: jobs.elastic.co,
	// jobs.innovecs.com and powerprozesse.recruitee.com are kept as apply URLs too.
	for _, host := range []string{
		"job-boards.greenhouse.io",
		"jobs.smartrecruiters.com",
		"apply.workable.com",
		"jobs.ashbyhq.com",
		"jobs.elastic.co",
		"jobs.innovecs.com",
		"powerprozesse.recruitee.com",
	} {
		require.Positive(t, hosts[host], host)
	}

	// A card age becomes PostedAt when the detail page has no datePosted.
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	posted, ok := postedFromAge(now, "6d ago")
	require.True(t, ok)
	require.Equal(t, now.Add(-6*24*time.Hour), posted)
}

// A role lane titles its cards with h3 (h2 is taken by the reader group headings), so a
// selector bound to h2 parsed 0 cards and every ingest-remotehunt-jobs/* run failed on the
// ItemList mismatch. Both heading levels must yield the same card facts.
func TestParseLanePage_roleLaneCardsUseH3(t *testing.T) {
	page, err := parseLanePage([]byte(roleLaneHTML), SiteOrigin+roleLanePath)
	require.NoError(t, err)
	require.Len(t, page.Cards, 20)
	require.Equal(t, 20, page.ItemListCount)
	require.True(t, page.HasNext)

	first := page.Cards[0]
	require.Equal(t, "Sr. Backend Engineer (Go, Python) | remote, CIM", first.Title)
	require.Equal(t, "Human Rise Agency", first.Company)
	require.Equal(t, "Bucharest, Romania (Remote)", first.LocationRaw)
	require.Equal(t, "22d ago", first.AgeText)
	require.Equal(t, "https://www.careers-page.com/humanrise/job/LR58768R", first.ApplyURL)

	for _, card := range page.Cards {
		require.NotEmpty(t, card.Title)
		require.NotEmpty(t, card.Company)
		require.True(t, strings.HasPrefix(card.DetailPath, "/job/"), card.DetailPath)
	}
}

func TestParseLanePage_itemListMismatchIsLabelledError(t *testing.T) {
	short := `<!doctype html><html><head>
<script type="application/ld+json">
{"@context":"https://schema.org","@graph":[{"@type":"ItemList","numberOfItems":3,"itemListElement":[
{"@type":"ListItem","position":1,"url":"https://remotehunt.app/job/a","name":"A"},
{"@type":"ListItem","position":2,"url":"https://remotehunt.app/job/b","name":"B"},
{"@type":"ListItem","position":3,"url":"https://remotehunt.app/job/c","name":"C"}]}]}
</script></head><body>
<article><div><div><h2><a href="/job/a">A</a></h2><p>Acme</p></div></div>
<p data-testid="card-meta">Romania (Remote) · 6d ago</p></article>
<article><div><div><h2><a href="/job/b">B</a></h2><p>Beta</p></div></div>
<p data-testid="card-meta">Romania (Remote) · 6d ago</p></article>
</body></html>`
	_, err := parseLanePage([]byte(short), SiteOrigin+lanePath)
	require.Error(t, err)
	require.Contains(t, err.Error(), "ItemList")
	require.Contains(t, err.Error(), "parsed 2 cards")
}

func TestParseDetailHTML_scopeRemoteAndDate(t *testing.T) {
	facts, err := parseDetailHTML(detailHTML)
	require.NoError(t, err)
	require.Equal(t, "Interview Engineer", facts.Title)
	require.Equal(t, "Interview Engineering", facts.Company)
	require.Equal(t, []string{"Romania"}, facts.LocationTexts)
	require.NotNil(t, facts.Remote)
	require.True(t, *facts.Remote)
	require.Equal(t, time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC), facts.PostedAt)
	require.NotEmpty(t, facts.Description)
	require.NotContains(t, facts.Description, "<p>")
	require.Contains(t, facts.Description, "Interview Engineers")

	c := &RemoteHunt{Countries: testCountriesResolver(t)}
	loc := c.locationOf(laneCard{LocationRaw: "Remote (Romania)"}, facts, facts.Remote)
	require.Equal(t, schema.LocationRemote, loc.Type)
	require.Equal(t, []string{"RO"}, loc.Countries)
	require.Empty(t, loc.Regions)
	require.Equal(t, "Romania", loc.Raw)
}

func TestFetchWithQuery_laneDetailMergeAndPageCeiling(t *testing.T) {
	var mu sync.Mutex
	var laneURLs, detailPaths, agents []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		agents = append(agents, r.Header.Get("User-Agent"))
		mu.Unlock()
		require.Equal(t, http.MethodGet, r.Method)
		require.Empty(t, r.URL.RawQuery, "lanes must never be requested as a query string")
		switch {
		case r.URL.Path == lanePath+"/page/11":
			t.Errorf("page/11 requested: %s", r.URL.Path)
			http.NotFound(w, r)
		case r.URL.Path == lanePath || strings.HasPrefix(r.URL.Path, lanePath+"/page/"):
			mu.Lock()
			laneURLs = append(laneURLs, r.URL.Path)
			mu.Unlock()
			writeHTML(w, laneHTML)
		case strings.HasPrefix(r.URL.Path, "/job/"):
			mu.Lock()
			detailPaths = append(detailPaths, r.URL.Path)
			mu.Unlock()
			if r.URL.Path == fixtureDetailPath {
				writeHTML(w, detailHTML)
				return
			}
			writeHTML(w, fakeDetailPage(r.URL.Path))
		default:
			t.Errorf("unexpected path %s", r.URL.RequestURI())
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	c := &RemoteHunt{
		HTTPClient: &http.Client{Transport: rewriteHost(srv.URL)},
		Countries:  testCountriesResolver(t),
		Now:        func() time.Time { return time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC) },
	}
	jobs, err := c.FetchWithQuery(context.Background(), DefaultLane)
	require.NoError(t, err)
	require.Equal(t, SourceName, c.Name())

	// Every page of this lane carries rel="next", so pagination stops at the ceiling.
	want := []string{lanePath}
	for page := 2; page <= MaxLanePages; page++ {
		want = append(want, fmt.Sprintf("%s/page/%d", lanePath, page))
	}
	require.Equal(t, want, laneURLs)
	for _, p := range laneURLs {
		require.NotContains(t, p, "/page/11")
	}
	// Detail pages are fetched once per listing; pages 2..10 repeat the same 30 cards.
	require.Len(t, detailPaths, 30)
	require.Len(t, jobs, 30)
	for _, agent := range agents {
		require.Equal(t, utils.DefaultUserAgent, agent)
	}

	first := jobs[0]
	require.Equal(t, SourceName, first.Source)
	require.Equal(t, "Interview Engineer", first.Title)
	require.Equal(t, "Interview Engineering", first.Company)
	require.Equal(t, SiteOrigin+fixtureDetailPath, first.URL)
	require.Equal(t, "https://job-boards.greenhouse.io/interviewengineering/jobs/8960587002", first.ApplyURL)
	require.Equal(t, time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC), first.PostedAt)
	require.Equal(t, schema.LocationRemote, first.Location.Type)
	require.Equal(t, []string{"RO"}, first.Location.Countries)
	require.Empty(t, first.SalaryRaw)
	require.NotEmpty(t, first.ID)

	var noApply int
	for _, j := range jobs {
		require.Equal(t, []string{"RO"}, j.Location.Countries)
		require.Equal(t, schema.LocationRemote, j.Location.Type)
		require.Empty(t, j.SalaryRaw)
		require.True(t, strings.HasPrefix(j.URL, SiteOrigin+"/job/"))
		require.False(t, j.PostedAt.IsZero())
		if j.ApplyURL == "" {
			noApply++
		}
	}
	require.Equal(t, 1, noApply)
}

func TestFetchWithQuery_detailFailureDropsOneRow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == lanePath:
			writeHTML(w, laneHTML)
		case r.URL.Path == fixtureDetailPath:
			http.NotFound(w, r)
		case strings.HasPrefix(r.URL.Path, "/job/"):
			writeHTML(w, fakeDetailPage(r.URL.Path))
		default:
			t.Errorf("unexpected path %s", r.URL.RequestURI())
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	c := &RemoteHunt{
		HTTPClient: &http.Client{Transport: rewriteHost(srv.URL)},
		Countries:  testCountriesResolver(t),
		MaxPages:   1,
	}
	jobs, err := c.Fetch(context.Background())
	require.NoError(t, err)
	require.Len(t, jobs, 29)
	for _, j := range jobs {
		require.NotEqual(t, SiteOrigin+fixtureDetailPath, j.URL)
	}
}

func TestFetchWithQuery_unknownLaneErrorsWithoutFetching(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		http.NotFound(w, nil)
	}))
	t.Cleanup(srv.Close)
	c := &RemoteHunt{HTTPClient: &http.Client{Transport: rewriteHost(srv.URL)}}

	// No vue lane exists on this board.
	_, err := c.FetchWithQuery(context.Background(), "jobs/remote-vue-developer")
	require.Error(t, err)
	require.Contains(t, err.Error(), "allow-list")

	_, err = c.FetchWithQuery(context.Background(), "jobs?q=golang")
	require.Error(t, err)

	_, err = c.FetchWithQuery(context.Background(), "search/golang")
	require.Error(t, err)

	require.Zero(t, calls)
}

func TestLaneURLs_pathSlugsOnly(t *testing.T) {
	root, err := LanePageURL(DefaultLane, 1)
	require.NoError(t, err)
	require.Equal(t, SiteOrigin+lanePath, root)
	require.NotContains(t, root, "?")

	p3, err := LanePageURL("jobs/remote-golang-developer", 3)
	require.NoError(t, err)
	require.Equal(t, SiteOrigin+"/jobs/remote-golang-developer/page/3", p3)

	_, err = LanePageURL(DefaultLane, MaxLanePages+1)
	require.Error(t, err)

	for _, lane := range AllowedLanes() {
		got, err := ValidateLane(lane, nil)
		require.NoError(t, err)
		require.Equal(t, lane, got)
	}

	// The collector's own allow-list wins over the built-in one.
	_, err = ValidateLane("remote-jobs/germany/engineering", []string{"remote-jobs/germany/engineering"})
	require.NoError(t, err)
	_, err = ValidateLane(DefaultLane, []string{"remote-jobs/germany/engineering"})
	require.Error(t, err)
}

func writeHTML(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(body))
}

// fakeDetailPage renders a minimal /job/<slug> page shaped like the saved fixture:
// JobPosting ld+json inside an @graph, TELECOMMUTE, Romania, date-only datePosted.
func fakeDetailPage(path string) string {
	slug := strings.TrimPrefix(path, "/job/")
	return `<!doctype html><html><head>
<script type="application/ld+json">
{"@context":"https://schema.org","@graph":[{"@type":"JobPosting",
"title":"Engineer ` + slug + `",
"description":"<p>Remote role for ` + slug + `</p>",
"datePosted":"2026-11-20",
"employmentType":"FULL_TIME",
"hiringOrganization":{"@type":"Organization","name":"Company ` + slug + `"},
"jobLocationType":"TELECOMMUTE",
"applicantLocationRequirements":[{"@type":"Country","name":"Romania"}],
"jobLocation":null,"baseSalary":null},
{"@type":"BreadcrumbList","itemListElement":[]}]}
</script></head><body><main><h1>Engineer</h1></main></body></html>`
}

type hostRewrite struct {
	base string
	next http.RoundTripper
}

func rewriteHost(base string) hostRewrite {
	return hostRewrite{base: base, next: http.DefaultTransport}
}

func (h hostRewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	target, err := url.Parse(h.base)
	if err != nil {
		return nil, err
	}
	clone := req.Clone(req.Context())
	clone.URL.Scheme = target.Scheme
	clone.URL.Host = target.Host
	clone.Host = target.Host
	return h.next.RoundTrip(clone)
}

// A detail page without jobLocationType must still produce a remote row: the lane card says
// "Romania (Remote)" and the keyword rule reads it, so Location.Type is never left blank.
func TestJobFrom_remoteAndPositionWithoutTelecommute(t *testing.T) {
	c := &RemoteHunt{Countries: testCountriesResolver(t)}
	card := laneCard{
		Title:       "Senior Frontend Engineer",
		Company:     "Acme",
		LocationRaw: "Romania (Remote)",
		ApplyURL:    "https://jobs.ashbyhq.com/acme/1",
	}
	facts := detailFacts{Description: "Remote-first engineering team.", LocationTexts: []string{"Romania"}}

	job, err := c.jobFrom(card, facts, "https://remotehunt.app/job/senior-frontend-engineer-acme")
	require.NoError(t, err)
	require.Equal(t, schema.LocationRemote, job.Location.Type)
	require.Equal(t, []string{"RO"}, job.Location.Countries)
	require.NotNil(t, job.Position)
	require.Equal(t, schema.PositionLabelFrontend.String(), *job.Position)
}
