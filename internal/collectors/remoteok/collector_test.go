package remoteok

import (
	"context"
	_ "embed"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/andrewmysliuk/jobhound_core/internal/collectors/utils"
	"github.com/andrewmysliuk/jobhound_core/internal/domain/schema"
	domainutils "github.com/andrewmysliuk/jobhound_core/internal/domain/utils"
)

//go:embed testdata/api_minimal.json
var apiMinimalJSON []byte

func testCountriesResolver(t *testing.T) *utils.CountryResolver {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
	p := filepath.Join(repoRoot, "data", "countries.json")
	f, err := os.Open(p)
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.Close() })
	r, err := utils.LoadCountryResolver(f)
	require.NoError(t, err)
	return r
}

func fixtureServer(t *testing.T, body []byte, status int) (*httptest.Server, *int) {
	t.Helper()
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, "application/json", r.Header.Get("Accept"))
		require.NotEmpty(t, r.Header.Get("User-Agent"))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func fetchFixture(t *testing.T) []schema.Job {
	t.Helper()
	srv, calls := fixtureServer(t, apiMinimalJSON, http.StatusOK)
	c := &RemoteOK{HTTPClient: srv.Client(), Countries: testCountriesResolver(t), APIURL: srv.URL}
	jobs, err := c.Fetch(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, *calls, "remoteok must be one GET: no pagination exists")
	return jobs
}

// The feed's element [0] is the {last_updated, legal} header, never a job.
func TestFetch_skipsLegalHeaderElement(t *testing.T) {
	jobs := fetchFixture(t)
	require.Len(t, jobs, 9, "9 job rows in a 10-element fixture")
	for _, j := range jobs {
		require.Equal(t, SourceName, j.Source)
		require.NotEmpty(t, j.Title)
		require.NotEmpty(t, j.Company)
		require.NotEmpty(t, j.ID)
	}
}

func TestFetch_fieldMapping(t *testing.T) {
	jobs := fetchFixture(t)
	j := jobs[0]

	require.Equal(t, "Backend Engineer", j.Title)
	require.Equal(t, "Acme", j.Company)
	wantURL, err := domainutils.NormalizeListingURL("https://remoteok.com/remote-jobs/remote-backend-engineer-acme-1001")
	require.NoError(t, err)
	require.Equal(t, wantURL, j.URL, "mixed-case remoteOK.com host must normalize")
	require.Equal(t, wantURL, j.ApplyURL)
	require.Equal(t, time.Unix(1795449627, 0).UTC(), j.PostedAt)
	require.Equal(t, "Senior backend engineer. Fully remote.", j.Description)
	require.Equal(t, []string{"backend", "golang"}, j.Tags, "tags trimmed and deduped case-insensitively")
	require.NotNil(t, j.Position)
	require.Equal(t, "backend", *j.Position)
	require.Equal(t, schema.LocationRemote, j.Location.Type)
}

// RO3: the location enum resolves without parsing; an empty location invents nothing.
func TestFetch_locationEnumTable(t *testing.T) {
	jobs := fetchFixture(t)
	byCompany := make(map[string]schema.Job, len(jobs))
	for _, j := range jobs {
		byCompany[j.Company] = j
	}

	cases := []struct {
		company   string
		raw       string
		countries []string
		regions   []string
	}{
		{company: "Acme", raw: "US Only", countries: []string{"US"}},
		{company: "Globex", raw: "Europe", regions: []string{schema.RegionCodeEurope.String()}},
		{company: "Initech", raw: "Worldwide", regions: []string{schema.RegionCodeWorldwide.String()}},
		{company: "Umbrella", raw: "EMEA", regions: []string{schema.RegionCodeEMEA.String()}},
		{company: "Soylent", raw: "UK Only", countries: []string{"GB"}},
		{company: "Hooli", raw: "Canada Only", countries: []string{"CA"}},
		{company: "Vehement", raw: "Latin America", regions: []string{schema.RegionCodeLATAM.String()}},
	}
	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			j, ok := byCompany[tc.company]
			require.True(t, ok)
			require.Equal(t, tc.raw, j.Location.Raw)
			require.Equal(t, tc.countries, j.Location.Countries)
			require.Equal(t, tc.regions, j.Location.Regions)
		})
	}

	t.Run("empty location", func(t *testing.T) {
		j := byCompany["Stark"]
		require.Empty(t, j.Location.Raw)
		require.Empty(t, j.Location.Countries)
		require.Empty(t, j.Location.Regions)
		require.Empty(t, j.Location.Timezone)
	})

	t.Run("mojibake repaired", func(t *testing.T) {
		j := byCompany["Wayne"]
		require.Equal(t, "München", j.Location.Raw)
		require.Equal(t, "Join the world’s best Vue team. Remote from München.", j.Description,
			"description carries the same double encoding as location")
		require.Empty(t, j.Location.Regions, "a city name must not become a region")
		require.Equal(t, []string{"vue"}, j.Tags)
	})
}

// RO4: salary is present on ~2% of rows; absent is "" and never "0".
func TestFetch_salaryRaw(t *testing.T) {
	jobs := fetchFixture(t)
	byCompany := make(map[string]string, len(jobs))
	for _, j := range jobs {
		byCompany[j.Company] = j.SalaryRaw
	}
	require.Equal(t, "70000-80000 USD", byCompany["Acme"])
	require.Equal(t, "128091 USD", byCompany["Initech"], "equal bounds collapse to one figure")
	require.Equal(t, "", byCompany["Globex"], "salary_min/max of 0 is absent, not zero pay")
	require.Equal(t, "", byCompany["Stark"])
}

func TestFetch_HTTPErrors(t *testing.T) {
	t.Parallel()
	t.Run("429 is labelled", func(t *testing.T) {
		srv, _ := fixtureServer(t, []byte(`{"error":"slow down"}`), http.StatusTooManyRequests)
		c := &RemoteOK{HTTPClient: srv.Client(), APIURL: srv.URL}
		_, err := c.Fetch(context.Background())
		require.Error(t, err)
		require.Contains(t, err.Error(), "remoteok: HTTP 429")
	})
	t.Run("non-2xx is labelled", func(t *testing.T) {
		srv, _ := fixtureServer(t, []byte("gone"), http.StatusGone)
		c := &RemoteOK{HTTPClient: srv.Client(), APIURL: srv.URL}
		_, err := c.Fetch(context.Background())
		require.Error(t, err)
		require.Contains(t, err.Error(), "remoteok: HTTP 410")
	})
	t.Run("empty array", func(t *testing.T) {
		srv, _ := fixtureServer(t, []byte("[]"), http.StatusOK)
		c := &RemoteOK{HTTPClient: srv.Client(), APIURL: srv.URL}
		_, err := c.Fetch(context.Background())
		require.Error(t, err)
		require.Contains(t, err.Error(), "empty feed array")
	})
}

func TestFetch_maxJobsCap(t *testing.T) {
	srv, _ := fixtureServer(t, apiMinimalJSON, http.StatusOK)
	c := &RemoteOK{HTTPClient: srv.Client(), Countries: testCountriesResolver(t), APIURL: srv.URL, MaxJobs: 3}
	jobs, err := c.Fetch(context.Background())
	require.NoError(t, err)
	require.Len(t, jobs, 3)
}

func TestName(t *testing.T) {
	require.Equal(t, "remoteok", (&RemoteOK{}).Name())
}
