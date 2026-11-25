package arbeitnow

import (
	"context"
	_ "embed"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

//go:embed testdata/page1.json
var page1JSON []byte

//go:embed testdata/detail.html
var detailHTML string

const (
	slugVue     = "senior-vue-developer-berlin-1"
	slugGolang  = "golang-engineer-remote-2"
	slugDentist = "zahnmedizinische-fachangestellte-koeln-3"
	slugGone    = "typescript-developer-gone-4"

	applyRedirect = "https://job-boards.greenhouse.io/escapedco/jobs/4465263009?utm_source=arbeitnow.com&ref=arbeitnow.com"
	applyExpected = "https://job-boards.greenhouse.io/escapedco/jobs/4465263009"
)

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

// fakeBoard serves the page-1 fixture with every row URL rewritten onto the test server,
// an empty page 2, a detail page per slug, a 302 apply redirect, and a 410 for the expired slug.
type fakeBoard struct {
	server *httptest.Server
	mu     sync.Mutex
	// pages records every ?page= value the collector asked for, in order.
	pages []string
	// paths records every non-API path the collector asked for.
	paths []string
	// detailStatus overrides the job-page status for one slug.
	detailStatus map[string]int
	// apiStatus, when non-zero, is returned for every API page instead of JSON.
	apiStatus int
	// detailBody overrides the job-page body for one slug.
	detailBody map[string]string
}

func newFakeBoard(t *testing.T) *fakeBoard {
	t.Helper()
	b := &fakeBoard{
		detailStatus: map[string]int{slugGone: http.StatusGone},
		detailBody:   map[string]string{},
	}
	b.server = httptest.NewServer(http.HandlerFunc(b.handle))
	t.Cleanup(b.server.Close)
	return b
}

func (b *fakeBoard) handle(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if r.URL.Path == "/api/job-board-api" {
		page := r.URL.Query().Get("page")
		b.pages = append(b.pages, page)
		if b.apiStatus != 0 {
			w.Header().Set("x-ratelimit-limit", "50")
			w.WriteHeader(b.apiStatus)
			_, _ = w.Write([]byte(`{"message":"Too Many Attempts."}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if page == "1" {
			_, _ = w.Write(b.rewrittenPage1())
			return
		}
		_, _ = w.Write([]byte(`{"data":[],"links":{"last":null},"meta":{}}`))
		return
	}

	b.paths = append(b.paths, r.URL.Path)
	if strings.HasSuffix(r.URL.Path, "/apply") {
		w.Header().Set("Location", applyRedirect)
		w.WriteHeader(http.StatusFound)
		return
	}
	slug := filepath.Base(r.URL.Path)
	if code, ok := b.detailStatus[slug]; ok {
		w.WriteHeader(code)
		_, _ = w.Write([]byte("gone"))
		return
	}
	w.Header().Set("Content-Type", "text/html")
	if body, ok := b.detailBody[slug]; ok {
		_, _ = w.Write([]byte(body))
		return
	}
	_, _ = w.Write([]byte(detailHTML))
}

// rewrittenPage1 points every row URL at the test server, keeping the fixture's paths.
func (b *fakeBoard) rewrittenPage1() []byte {
	var env struct {
		Data  []map[string]any `json:"data"`
		Links map[string]any   `json:"links"`
		Meta  map[string]any   `json:"meta"`
	}
	if err := json.Unmarshal(page1JSON, &env); err != nil {
		panic(err)
	}
	for _, row := range env.Data {
		raw, _ := row["url"].(string)
		row["url"] = b.server.URL + strings.TrimPrefix(raw, "https://www.arbeitnow.com")
	}
	out, err := json.Marshal(env)
	if err != nil {
		panic(err)
	}
	return out
}

func (b *fakeBoard) collector(t *testing.T) *Arbeitnow {
	t.Helper()
	return &Arbeitnow{
		HTTPClient:        b.server.Client(),
		Countries:         testCountriesResolver(t),
		APIURL:            b.server.URL + "/api/job-board-api",
		InterRequestDelay: -1,
		Now:               func() time.Time { return time.Date(2025, 11, 25, 0, 0, 0, 0, time.UTC) },
	}
}

func (b *fakeBoard) snapshot() (pages, paths []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.pages...), append([]string(nil), b.paths...)
}

func jobBySlug(t *testing.T, jobs []schema.Job, slug string) schema.Job {
	t.Helper()
	for _, j := range jobs {
		if strings.HasSuffix(j.URL, slug) {
			return j
		}
	}
	t.Fatalf("no job for slug %q in %d jobs", slug, len(jobs))
	return schema.Job{}
}

func TestFetch_pagingPrefilterDetailAndApply(t *testing.T) {
	board := newFakeBoard(t)
	c := board.collector(t)

	jobs, err := c.Fetch(context.Background())
	require.NoError(t, err, "a 410 row must not fail the run")
	require.Len(t, jobs, 2, "the off-keyword row and the 410 row are both dropped")

	pages, paths := board.snapshot()
	require.Equal(t, []string{"1", "2"}, pages, "paging stops on an empty data array, not on meta/links.last")

	// AN3: the off-keyword row never reaches a detail fetch.
	for _, p := range paths {
		require.NotContains(t, p, slugDentist)
	}
	// AN5: the 410 job page stops before its apply endpoint is asked for.
	require.Contains(t, paths, "/jobs/companies/gone-co/"+slugGone)
	require.NotContains(t, paths, "/jobs/companies/gone-co/"+slugGone+"/apply")

	vue := jobBySlug(t, jobs, slugVue)
	require.Equal(t, SourceName, vue.Source)
	require.Equal(t, "Senior Vue Developer", vue.Title)
	require.Equal(t, "Escaped Co", vue.Company)
	require.NotEmpty(t, vue.ID)
	// AN2: double-escaped markup unescapes before the tag strip, so no entities survive.
	require.Equal(t, "About us We build things with Vue & TypeScript.", vue.Description)
	// AN4: addressCountry is already an ISO code and lands in Location.Countries.
	require.Equal(t, []string{"DE"}, vue.Location.Countries)
	require.Equal(t, "Berlin", vue.Location.Raw)
	require.Equal(t, schema.LocationOffice, vue.Location.Type)
	require.Contains(t, vue.Tags, "FULL_TIME")
	// datePosted on the job page wins over the list created_at.
	require.Equal(t, time.Date(2025, 11, 24, 14, 20, 0, 0, time.UTC), vue.PostedAt)
	// AN5: the 302 target becomes ApplyURL with the tracking params gone.
	require.Equal(t, applyExpected, vue.ApplyURL)

	golang := jobBySlug(t, jobs, slugGolang)
	// AN2: a raw-HTML description comes out just as clean.
	require.Equal(t, "We run Go services. Fully remote team.", golang.Description)
	require.Equal(t, schema.LocationRemote, golang.Location.Type)
	require.Equal(t, []string{"DE"}, golang.Location.Countries)
}

func TestFetch_listOnlyModeSkipsDetailAndApply(t *testing.T) {
	board := newFakeBoard(t)
	c := board.collector(t)
	c.SkipDetail = true

	jobs, err := c.Fetch(context.Background())
	require.NoError(t, err)
	// Nothing is dropped as gone or expired: the job page is never read.
	require.Len(t, jobs, 3)

	_, paths := board.snapshot()
	require.Empty(t, paths, "list-only mode makes no detail or apply request")

	vue := jobBySlug(t, jobs, slugVue)
	require.Empty(t, vue.Location.Countries, "the list response carries only a city")
	require.Empty(t, vue.ApplyURL)
	// The list created_at is the only posted date available.
	require.Equal(t, time.Unix(1764000000, 0).UTC(), vue.PostedAt)
}

func TestFetch_expiredValidThroughIsDropped(t *testing.T) {
	board := newFakeBoard(t)
	c := board.collector(t)
	// The fixture's validThrough is 2027-01-06; move the clock past it.
	c.Now = func() time.Time { return time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC) }

	jobs, err := c.Fetch(context.Background())
	require.NoError(t, err)
	require.Empty(t, jobs)
}

func TestFetch_maxPagesCapsPaging(t *testing.T) {
	board := newFakeBoard(t)
	c := board.collector(t)
	c.SkipDetail = true
	c.MaxPages = 1

	_, err := c.Fetch(context.Background())
	require.NoError(t, err)
	pages, _ := board.snapshot()
	require.Equal(t, []string{"1"}, pages)
}

func TestFetch_rateLimitErrorNamesTheLimit(t *testing.T) {
	board := newFakeBoard(t)
	board.apiStatus = http.StatusTooManyRequests
	c := board.collector(t)

	_, err := c.Fetch(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), "429")
	require.Contains(t, err.Error(), "x-ratelimit-limit: 50")
}

func TestKeepRow_titleOrTagsOnly(t *testing.T) {
	kw := DefaultKeywords()

	require.True(t, KeepRow(jobWire{Title: "Senior Vue Developer"}, kw))
	require.True(t, KeepRow(jobWire{Title: "Entwickler (m/w/d)", Tags: []string{"Golang"}}, kw),
		"a keyword in tags is enough")
	require.False(t, KeepRow(jobWire{Title: "Zahnmedizinische Fachangestellte", Tags: []string{"Healthcare"}}, kw))
	require.False(t, KeepRow(jobWire{
		Title:       "Zahnmedizinische Fachangestellte",
		Description: "We also use TypeScript internally",
	}, kw), "the description is not part of the prefilter: it is the expensive field")
	require.True(t, KeepRow(jobWire{Title: "Anything"}, nil), "an empty allow set keeps every row")
	require.True(t, KeepRow(jobWire{Title: "Senior VUE Developer"}, []string{"vue"}), "matching ignores case")
}

func TestPlainDescription_bothEscapingStyles(t *testing.T) {
	escaped := "&lt;p&gt;Vue &amp;amp; TypeScript&lt;/p&gt;"
	raw := "<p>Vue &amp; TypeScript</p>"
	require.Equal(t, "Vue & TypeScript", PlainDescription(escaped))
	require.Equal(t, "Vue & TypeScript", PlainDescription(raw))
	require.Equal(t, "", PlainDescription("  "))
}

func TestParseDetailHTML_graphJobPosting(t *testing.T) {
	facts, err := ParseDetailHTML(detailHTML)
	require.NoError(t, err)
	require.Equal(t, "DE", facts.CountryCode)
	require.Equal(t, "FULL_TIME", facts.EmploymentType)
	require.Equal(t, time.Date(2025, 11, 24, 14, 20, 0, 0, time.UTC), facts.PostedAt)
	require.Equal(t, time.Date(2027, 1, 6, 3, 55, 14, 0, time.UTC), facts.ValidThrough)
}

func TestStripApplyTracking(t *testing.T) {
	got, err := StripApplyTracking("https://jobs.ashbyhq.com/acme/abc?utm_source=arbeitnow.com&ref=arbeitnow.com&gh_jid=7")
	require.NoError(t, err)
	require.Equal(t, "https://jobs.ashbyhq.com/acme/abc?gh_jid=7", got)

	got, err = StripApplyTracking("https://jobs.ashbyhq.com/acme/abc")
	require.NoError(t, err)
	require.Equal(t, "https://jobs.ashbyhq.com/acme/abc", got)
}

func TestNormalizeCountryCode_rejectsNonCodes(t *testing.T) {
	require.Equal(t, "DE", normalizeCountryCode("de"))
	require.Equal(t, "", normalizeCountryCode("Germany"))
	require.Equal(t, "", normalizeCountryCode("D1"))
	require.Equal(t, "", normalizeCountryCode(""))
}

// The list row's city is resolved so a row carries a scope even when the job page has no
// addressCountry; merging the detail must not erase it, or gate_location returns nil and the
// row passes every geo cut into paid enrich.
func TestJobFromWire_cityScopeSurvivesDetailWithoutCountry(t *testing.T) {
	j, err := jobFromWire(testCountriesResolver(t), jobWire{
		Slug:        "vue-developer-muenchen-1",
		CompanyName: "Acme",
		Title:       "Vue Developer",
		URL:         "https://www.arbeitnow.com/jobs/companies/acme/vue-developer-muenchen-1",
		Location:    "München, Germany",
	})
	require.NoError(t, err)
	require.Equal(t, []string{"DE"}, j.Location.Countries)
	require.Equal(t, "München, Germany", j.Location.Raw)

	mergeDetail(&j, detailFacts{EmploymentType: "FULL_TIME"}, applyExpected)
	require.Equal(t, []string{"DE"}, j.Location.Countries, "a job page without addressCountry must not erase the list scope")
	require.Equal(t, applyExpected, j.ApplyURL)
}
