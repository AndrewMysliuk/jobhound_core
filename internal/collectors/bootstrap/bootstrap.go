// Package bootstrap wires MVP collectors for composition roots (cmd/agent, cmd/worker).
package bootstrap

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/andrewmysliuk/jobhound_core/internal/collectors"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/arbeitnow"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/archgee"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/archinect"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/baunetz"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/bdla"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/bestjobs"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/browserfetch"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/builtin"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/competitionline"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/consider"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/dezeen"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/dou"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/echojobs"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/ejobs"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/europeremotely"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/getro"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/golangcafe"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/himalayas"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/hipo"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/landscapeinstitute"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/remotehunt"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/remoteok"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/remotifyeurope"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/riba"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/utils"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/vuejobs"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/wellfound"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/weworkremotely"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/workingnomads"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/worldarchitects"
	"github.com/andrewmysliuk/jobhound_core/internal/config"
)

// Collectors is the set of MVP collectors built by MVPCollectors.
// A nil field means that source is not available in this process:
// Himalayas is nil when its config disables it, GolangCafe and Echojobs when no rod fetcher
// was built (Echojobs also when its config disables it), Arbeitnow when its config disables it.
type Collectors struct {
	EuropeRemotely     collectors.Collector
	WorkingNomads      collectors.Collector
	BuiltIn            collectors.Collector
	Himalayas          collectors.Collector
	RemotifyEurope     collectors.Collector
	RemoteHunt         collectors.Collector
	RemoteOK           collectors.Collector
	WeWorkRemotely     collectors.Collector
	Wellfound          collectors.Collector
	VueJobs            collectors.Collector
	GolangCafe         collectors.Collector
	Echojobs           collectors.Collector
	BestJobs           collectors.Collector
	Hipo               collectors.Collector
	Ejobs              collectors.Collector
	Dezeen             collectors.Collector
	Riba               collectors.Collector
	LandscapeInstitute collectors.Collector
	Archgee            collectors.Collector
	Archinect          collectors.Collector
	Competitionline    collectors.Collector
	Baunetz            collectors.Collector
	Bdla               collectors.Collector
	WorldArchitects    collectors.Collector
	Dou                collectors.Collector
	Arbeitnow          collectors.Collector

	// ConsiderBoards and GetroBoards hold one collector per Tenants() row.
	ConsiderBoards []collectors.Collector
	GetroBoards    []collectors.Collector
}

// MVPCollectors builds the MVP collectors and returns them in a Collectors struct, one field per source
// (shared HTTP client without jar).
// Use for debug HTTP per-source routes or tests.
// httpClient may be nil (defaults from collectors/utils). dataDir is JOBHOUND_DATA_DIR semantics:
// empty uses subdirectory "data" under the current working directory for countries.json.
// himCfg: when Disabled, himalayas is nil.
// builtinCfg from config.Load().BuiltinCollector (JOBHOUND_COLLECTOR_BUILTIN_*).
// browserCfg from config.Load().Browser (JOBHOUND_BROWSER_*); Enabled defaults true unless JOBHOUND_BROWSER_ENABLED=0.
// When Enabled and builtinCfg.UseBrowserForHTML, a rod-backed fetcher is shared by Built In, Golang Cafe and echojobs.
// echoCfg from config.Load().EchojobsCollector (JOBHOUND_COLLECTOR_ECHOJOBS_*); when Disabled or the rod fetcher is nil, echojobs is nil.
// arbCfg from config.Load().ArbeitnowCollector (JOBHOUND_COLLECTOR_ARBEITNOW_*); when Disabled, arbeitnow is nil.
// Collectors.ConsiderBoards and Collectors.GetroBoards are one collector per Tenants() row, sharing httpClient and the country resolver.
func MVPCollectors(ctx context.Context, httpClient *http.Client, dataDir string, builtinCfg config.BuiltinCollectorConfig, himCfg config.HimalayasCollectorConfig, echoCfg config.EchojobsCollectorConfig, arbCfg config.ArbeitnowCollectorConfig, browserCfg config.BrowserConfig, erCfg config.EuropeRemotelyConfig) (Collectors, error) {
	if httpClient == nil {
		httpClient = utils.NewHTTPClient()
	}
	cr, err := loadCountryResolver(dataDir)
	if err != nil {
		return Collectors{}, err
	}
	erHTTP := httpClient
	if proxy := strings.TrimSpace(erCfg.ProxyURL); proxy != "" {
		c, perr := utils.HTTPClientWithProxy(httpClient, proxy)
		if perr != nil {
			return Collectors{}, fmt.Errorf("collectors bootstrap: europe remotely proxy: %w", perr)
		}
		erHTTP = c
	}
	// Every europe_remotely lane shares this client, so they share one request stream:
	// the site's rate limit counts requests per IP, not per lane.
	erHTTP = utils.PacedClient(erHTTP, erCfg.MinInterval, erCfg.Cooldown)
	siteBase, err := europeremotely.DefaultSiteBase()
	if err != nil {
		return Collectors{}, err
	}
	// No nonce here: the collector discovers one per run. A nonce taken at process
	// start expires (WordPress nonces last at most a day) and the feed then 403s.
	feedForm := url.Values{
		"action":  {"erj_ajax_search"},
		"website": {""},
	}
	er := &europeremotely.EuropeRemotely{
		HTTPClient: erHTTP,
		FeedURL:    europeremotely.DefaultFeedURL,
		FeedForm:   feedForm,
		SiteBase:   siteBase,
		Countries:  cr,
	}
	wn := &workingnomads.WorkingNomads{
		HTTPClient: httpClient,
		Countries:  cr,
	}
	var rodFetch *browserfetch.RodFetcher
	if browserCfg.Enabled {
		f, ferr := browserfetch.NewRodFetcher(browserfetch.RodOptions{
			Bin:         browserCfg.Bin,
			UserDataDir: browserCfg.UserDataDir,
			NavTimeout:  browserCfg.NavTimeout,
			NoSandbox:   browserCfg.NoSandbox,
		})
		if ferr != nil {
			return Collectors{}, fmt.Errorf("collectors bootstrap: browser fetcher: %w", ferr)
		}
		rodFetch = f
	}
	var htmlFetch browserfetch.HTMLDocumentFetcher
	useBuiltinBrowser := rodFetch != nil && builtinCfg.UseBrowserForHTML
	if useBuiltinBrowser {
		htmlFetch = rodFetch
	}
	builtinColl := &builtin.BuiltIn{
		HTTPClient:          httpClient,
		InterRequestDelay:   builtinCfg.InterRequestDelay,
		HTMLDocumentFetcher: htmlFetch,
		UseBrowser:          useBuiltinBrowser,
	}
	var him *himalayas.Himalayas
	if !himCfg.Disabled {
		him = &himalayas.Himalayas{
			HTTPClient: httpClient,
			Countries:  cr,
			MaxPages:   himCfg.MaxPages,
		}
		if q := strings.TrimSpace(himCfg.Search); q != "" {
			him.UseSearch = true
			him.SearchQuery = q
			him.SearchStartPage = 1
		}
	}
	re := &remotifyeurope.RemotifyEurope{HTTPClient: httpClient, Countries: cr}
	rh := &remotehunt.RemoteHunt{HTTPClient: httpClient, Countries: cr}
	ro := &remoteok.RemoteOK{HTTPClient: httpClient, Countries: cr}
	wwr := &weworkremotely.WeWorkRemotely{HTTPClient: httpClient, Countries: cr}
	wf := &wellfound.Wellfound{HTTPClient: httpClient, Countries: cr}
	vj := &vuejobs.VueJobs{HTTPClient: httpClient}
	var gc collectors.Collector
	if htmlFetch != nil {
		gc = &golangcafe.GolangCafe{HTMLDocumentFetcher: htmlFetch, Countries: cr}
	}
	var ec collectors.Collector
	if htmlFetch != nil && !echoCfg.Disabled {
		ec = &echojobs.Echojobs{
			HTMLDocumentFetcher: htmlFetch,
			Countries:           cr,
			InterRequestDelay:   echoCfg.InterRequestDelay,
			MaxDetails:          echoCfg.MaxDetails,
			AllowCountries:      echojobs.DefaultAllowCountries(),
		}
	}
	// Typed nil in an interface field is not nil, so only a live fetcher is handed over.
	var considerSession browserfetch.SessionOpener
	if rodFetch != nil {
		considerSession = rodFetch
	}
	considerRows := consider.Tenants()
	considerColls := make([]collectors.Collector, 0, len(considerRows))
	for _, tenant := range considerRows {
		considerColls = append(considerColls, &consider.Board{
			HTTPClient: httpClient,
			Countries:  cr,
			Tenant:     tenant,
			Session:    considerSession,
		})
	}
	getroRows := getro.Tenants()
	getroColls := make([]collectors.Collector, 0, len(getroRows))
	for _, tenant := range getroRows {
		getroColls = append(getroColls, &getro.Board{
			HTTPClient: httpClient,
			Countries:  cr,
			Tenant:     tenant,
		})
	}
	bj := &bestjobs.BestJobs{HTTPClient: httpClient, Countries: cr}
	hp := &hipo.Hipo{HTTPClient: httpClient}
	ej := &ejobs.Ejobs{}
	dz := &dezeen.Dezeen{}
	rb := &riba.Riba{HTTPClient: httpClient}
	li := &landscapeinstitute.LandscapeInstitute{HTTPClient: httpClient}
	ag := &archgee.Archgee{HTTPClient: httpClient}
	an := &archinect.Archinect{HTTPClient: httpClient}
	cl := &competitionline.Competitionline{HTTPClient: httpClient}
	bn := &baunetz.Baunetz{HTTPClient: httpClient}
	bd := &bdla.Bdla{HTTPClient: httpClient}
	wa := &worldarchitects.WorldArchitects{}
	douColl := &dou.Dou{HTTPClient: httpClient}
	var arb collectors.Collector
	if !arbCfg.Disabled {
		arb = &arbeitnow.Arbeitnow{
			HTTPClient:        httpClient,
			Countries:         cr,
			MaxPages:          arbCfg.MaxPages,
			InterRequestDelay: arbCfg.InterRequestDelay,
			Keywords:          arbCfg.Keywords,
			SkipDetail:        !arbCfg.FetchDetail,
		}
	}
	if rodFetch != nil {
		ej.Fetcher = rodFetch
		dz.Fetcher = rodFetch
		wa.Fetcher = rodFetch
	}
	return Collectors{
		EuropeRemotely:     er,
		WorkingNomads:      wn,
		BuiltIn:            builtinColl,
		Himalayas:          him,
		RemotifyEurope:     re,
		RemoteHunt:         rh,
		RemoteOK:           ro,
		WeWorkRemotely:     wwr,
		Wellfound:          wf,
		VueJobs:            vj,
		GolangCafe:         gc,
		Echojobs:           ec,
		BestJobs:           bj,
		Hipo:               hp,
		Ejobs:              ej,
		Dezeen:             dz,
		Riba:               rb,
		LandscapeInstitute: li,
		Archgee:            ag,
		Archinect:          an,
		Competitionline:    cl,
		Baunetz:            bn,
		Bdla:               bd,
		WorldArchitects:    wa,
		Dou:                douColl,
		Arbeitnow:          arb,
		ConsiderBoards:     considerColls,
		GetroBoards:        getroColls,
	}, nil
}

func loadCountryResolver(dataDir string) (*utils.CountryResolver, error) {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		dir = "data"
	} else {
		dir = filepath.Clean(dir)
	}
	p := filepath.Join(dir, "countries.json")
	f, err := os.Open(p)
	if err != nil {
		return nil, fmt.Errorf("collectors bootstrap: countries file %q: %w", p, err)
	}
	defer func() { _ = f.Close() }()
	return utils.LoadCountryResolver(f)
}
