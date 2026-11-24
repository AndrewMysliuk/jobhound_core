package echojobs

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/andrewmysliuk/jobhound_core/internal/collectors/utils"
)

// fakeFetcher is a browserfetch.HTMLDocumentFetcher over saved pages, keyed by URL suffix.
type fakeFetcher struct {
	lane     []byte
	detail   []byte
	requests []string
	laneErr  error
}

func (f *fakeFetcher) FetchHTMLDocument(_ context.Context, rawURL string) ([]byte, error) {
	f.requests = append(f.requests, rawURL)
	if strings.Contains(rawURL, "/job/") {
		return f.detail, nil
	}
	if f.laneErr != nil {
		return nil, f.laneErr
	}
	return f.lane, nil
}

func testdataPath(t *testing.T, name string) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	return filepath.Join(filepath.Dir(file), "testdata", name)
}

func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(testdataPath(t, name))
	require.NoError(t, err)
	return b
}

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

func newTestCollector(t *testing.T, allow []string) (*Echojobs, *fakeFetcher) {
	t.Helper()
	fetcher := &fakeFetcher{
		lane:   readTestdata(t, "lane.html"),
		detail: readTestdata(t, "detail.html"),
	}
	return &Echojobs{
		HTMLDocumentFetcher: fetcher,
		Countries:           testCountriesResolver(t),
		InterRequestDelay:   -1,
		AllowCountries:      AllowSet(allow),
	}, fetcher
}

func TestParseLaneHTML_rows(t *testing.T) {
	rows, err := ParseLaneHTML(readTestdata(t, "lane.html"))
	require.NoError(t, err)
	// The free tier serves 24 unique job links on lane page 1.
	require.Len(t, rows, 24)

	paths := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		require.True(t, strings.HasPrefix(row.Path, "/job/"), row.Path)
		require.NotEmpty(t, row.Title)
		require.NotEmpty(t, row.Company)
		require.NotEmpty(t, row.AgeText)
		require.Contains(t, row.AgeText, "ago")
		require.NotContains(t, row.LocationText, "$")
		paths[row.Path] = struct{}{}
	}
	require.Len(t, paths, 24)

	first := rows[0]
	require.Equal(t, "/job/entrata-software-engineer-ai-document-processing-t5ohq", first.Path)
	require.Equal(t, "Software Engineer, AI Document Processing", first.Title)
	require.Equal(t, "Entrata", first.Company)
	require.Equal(t, "Pune, India", first.LocationText)
	require.Empty(t, first.SalaryText)

	var withSalary ListingRow
	for _, row := range rows {
		if row.SalaryText != "" {
			withSalary = row
			break
		}
	}
	require.Equal(t, "$170k–$250k", withSalary.SalaryText)
	require.NotEmpty(t, withSalary.LocationText)
}

func TestKeepRow_locationPrefilter(t *testing.T) {
	cr := testCountriesResolver(t)
	allow := AllowSet([]string{"DE", "NL", "ES", "PL", "GB", "FR", "IE"})

	cases := []struct {
		name string
		text string
		keep bool
	}{
		{"country outside allow set is dropped", "Pune, India", false},
		{"allowed country is kept", "Amsterdam, North Holland", true},
		{"unresolved city is kept", "Barcelona", true},
		{"remote marker is kept", "Remote · US-eligible", true},
		{"europe marker is kept", "Remote, Europe", true},
		{"worldwide marker is kept", "Remote - Worldwide", true},
		{"empty location is kept", "", true},
		{"other non-allowed country is dropped", "Cape Town, South Africa", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.keep, KeepRow(cr, allow, ListingRow{LocationText: tc.text}))
		})
	}

	// An empty allow set does no filtering at all.
	require.True(t, KeepRow(cr, nil, ListingRow{LocationText: "Pune, India"}))
}

func TestParseJobDetailHTML_fields(t *testing.T) {
	detail, err := ParseJobDetailHTML(string(readTestdata(t, "detail.html")), testCountriesResolver(t), "Pune, India")
	require.NoError(t, err)

	require.Equal(t, "Software Engineer, AI Document Processing", detail.Title)
	require.Equal(t, "Entrata", detail.Company)
	require.NotEmpty(t, detail.Description)
	require.NotContains(t, detail.Description, "<p>")

	require.False(t, detail.PostedAt.IsZero())
	require.Equal(t, 2026, detail.PostedAt.Year())
	require.Equal(t, "UTC", detail.PostedAt.Location().String())

	// skills is a comma string → Tags.
	require.Contains(t, detail.Tags, "Vue.js")
	require.Contains(t, detail.Tags, "Python")
	require.Contains(t, detail.Tags, "Tailwind CSS")

	// addressCountry is a country name, resolved through the country resolver.
	require.Equal(t, []string{"IN"}, detail.HiringCountries)
	require.Equal(t, "Pune, India", detail.HiringRaw)

	// baseSalary is absent on this page: SalaryRaw stays empty.
	require.Empty(t, detail.SalaryRaw)
}

func TestJobFromDetail_applyURLStaysEmpty(t *testing.T) {
	row := ListingRow{
		Path:         "/job/entrata-software-engineer-ai-document-processing-t5ohq",
		Company:      "Entrata",
		Title:        "Software Engineer, AI Document Processing",
		LocationText: "Pune, India",
	}
	detail, err := ParseJobDetailHTML(string(readTestdata(t, "detail.html")), testCountriesResolver(t), row.LocationText)
	require.NoError(t, err)

	job, err := JobFromDetail(row, detail)
	require.NoError(t, err)
	require.Equal(t, SourceName, job.Source)
	require.NotEmpty(t, job.ID)
	require.Equal(t, "https://echojobs.io/job/entrata-software-engineer-ai-document-processing-t5ohq", job.URL)
	// No employer apply link on the page: only "Sign in to apply" and sponsored /go/... ads.
	require.Empty(t, job.ApplyURL)
	require.Equal(t, []string{"IN"}, job.Location.Countries)
	require.NotEmpty(t, job.Tags)
	require.False(t, job.PostedAt.IsZero())
}

func TestFetchWithQuery_prefilterCutsDetailLoads(t *testing.T) {
	// Only Dutch and Spanish rows survive, so nothing with a resolved non-EU country is fetched.
	coll, fetcher := newTestCollector(t, []string{"NL", "ES"})
	jobs, err := coll.FetchWithQuery(context.Background(), "vue-jobs")
	require.NoError(t, err)

	laneRequests := 0
	detailRequests := 0
	for _, req := range fetcher.requests {
		require.NotContains(t, req, "page=")
		require.NotContains(t, req, "/_next/data/")
		require.NotContains(t, req, "/api")
		if strings.Contains(req, "/job/") {
			detailRequests++
			continue
		}
		laneRequests++
		require.Equal(t, "https://echojobs.io/vue-jobs", req)
	}
	require.Equal(t, 1, laneRequests)

	rows, err := ParseLaneHTML(readTestdata(t, "lane.html"))
	require.NoError(t, err)
	require.Less(t, detailRequests, len(rows), "prefilter must drop rows before any detail fetch")
	require.Positive(t, detailRequests)

	// Every detail load returns the same fixture, so dedupe by stable id leaves one job.
	require.Len(t, jobs, 1)
	require.Equal(t, SourceName, jobs[0].Source)
}

func TestFetchWithQuery_maxDetailsCap(t *testing.T) {
	coll, fetcher := newTestCollector(t, nil)
	coll.MaxDetails = 3
	_, err := coll.FetchWithQuery(context.Background(), "typescript-jobs")
	require.NoError(t, err)

	detailRequests := 0
	for _, req := range fetcher.requests {
		if strings.Contains(req, "/job/") {
			detailRequests++
		}
	}
	require.Equal(t, 3, detailRequests)
	require.Equal(t, "https://echojobs.io/typescript-jobs", fetcher.requests[0])
}

func TestFetchWithQuery_unknownLaneErrors(t *testing.T) {
	coll, fetcher := newTestCollector(t, nil)
	_, err := coll.FetchWithQuery(context.Background(), "romania-jobs")
	require.Error(t, err)
	require.Contains(t, err.Error(), "unknown lane slug")
	require.Empty(t, fetcher.requests, "an unknown slug must not reach the network")
}

func TestFetch_usesDefaultLane(t *testing.T) {
	coll, fetcher := newTestCollector(t, nil)
	coll.MaxDetails = 1
	_, err := coll.Fetch(context.Background())
	require.NoError(t, err)
	require.Equal(t, "https://echojobs.io/"+DefaultLane, fetcher.requests[0])
}

func TestNormalizeLane(t *testing.T) {
	for _, raw := range []string{"vue-jobs", "/vue-jobs/", " VUE-JOBS "} {
		lane, err := NormalizeLane(raw)
		require.NoError(t, err)
		require.Equal(t, "vue-jobs", lane)
	}
	for _, raw := range []string{"", "jobs", "software-jobs-in-romania", "../etc"} {
		_, err := NormalizeLane(raw)
		require.Error(t, err, raw)
	}
	require.Contains(t, KnownLanes(), "software-jobs-in-germany")
	require.Contains(t, KnownLanes(), "fullstack-engineer-jobs")
}

func TestJobDetailURL(t *testing.T) {
	u, err := JobDetailURL("/job/acme-engineer-abc12")
	require.NoError(t, err)
	require.Equal(t, "https://echojobs.io/job/acme-engineer-abc12", u)

	u, err = JobDetailURL("https://echojobs.io/job/acme-engineer-abc12")
	require.NoError(t, err)
	require.Equal(t, "https://echojobs.io/job/acme-engineer-abc12", u)

	_, err = JobDetailURL("")
	require.Error(t, err)
	_, err = JobDetailURL("/job/../admin")
	require.Error(t, err)
}

func TestSalaryRawFromBaseSalary(t *testing.T) {
	require.Empty(t, salaryRawFromBaseSalary(nil))
	require.Empty(t, salaryRawFromBaseSalary([]byte(`null`)))
	require.Equal(t, "USD 170000–250000 YEAR", salaryRawFromBaseSalary([]byte(
		`{"@type":"MonetaryAmount","currency":"USD","value":{"@type":"QuantitativeValue","minValue":170000,"maxValue":250000,"unitText":"YEAR"}}`)))
	require.Equal(t, "EUR 60000", salaryRawFromBaseSalary([]byte(
		`{"currency":"EUR","value":{"value":60000}}`)))
}
