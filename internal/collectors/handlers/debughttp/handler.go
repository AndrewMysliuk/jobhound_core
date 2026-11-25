// Package debughttp is development-only HTTP to exercise collectors (not the product API).
package debughttp

import (
	"net/http"

	"github.com/andrewmysliuk/jobhound_core/internal/collectors"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/arbeitnow"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/builtin"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/consider"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/dou"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/echojobs"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/europeremotely"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/getro"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/golangcafe"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/himalayas"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/remotehunt"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/remotifyeurope"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/vuejobs"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/wellfound"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/workingnomads"
	"github.com/andrewmysliuk/jobhound_core/internal/platform/logging"
	"github.com/rs/zerolog"
)

// PathEuropeRemotely is the registered method+path for the Europe Remotely debug fetch.
const PathEuropeRemotely = "POST /debug/collectors/europe_remotely"

// PathWorkingNomads is the registered method+path for the Working Nomads debug fetch.
const PathWorkingNomads = "POST /debug/collectors/working_nomads"

// PathHimalayas is the registered method+path for the Himalayas debug fetch.
const PathHimalayas = "POST /debug/collectors/himalayas"

// PathBuiltin is the registered method+path for the Built In debug fetch.
const PathBuiltin = "POST /debug/collectors/builtin"

// PathRemotifyEurope is the registered method+path for the Remotify Europe debug fetch.
const PathRemotifyEurope = "POST /debug/collectors/remotify_europe"

// PathRemotehunt is the registered method+path for the remotehunt debug fetch.
// The POST body "q" is the lane slug (e.g. "jobs/remote-golang-developer").
const PathRemotehunt = "POST /debug/collectors/remotehunt"

// PathRemoteOK is the registered method+path for the Remote OK debug fetch.
// The source is one GET with no query axis, so the POST body "q" is ignored.
const PathRemoteOK = "POST /debug/collectors/remoteok"

// PathWeWorkRemotely is the registered method+path for the We Work Remotely debug fetch.
const PathWeWorkRemotely = "POST /debug/collectors/we_work_remotely"

// PathWellfound is the registered method+path for the Wellfound debug fetch.
const PathWellfound = "POST /debug/collectors/wellfound"

// PathVueJobs is the registered method+path for the VueJobs debug fetch.
const PathVueJobs = "POST /debug/collectors/vue_jobs"

// PathGolangCafe is the registered method+path for the Golang Cafe debug fetch.
const PathGolangCafe = "POST /debug/collectors/golang_cafe"

// PathEchojobs is the registered method+path for the echojobs debug fetch.
// The POST body "q" is the lane slug (e.g. "vue-jobs"); "limit" caps detail loads per lane.
const PathEchojobs = "POST /debug/collectors/echojobs"

// PathConsider is the registered method+path for the Consider debug fetch.
const PathConsider = "POST /debug/collectors/consider"

// PathGetro is the registered method+path for the Getro debug fetch.
const PathGetro = "POST /debug/collectors/getro"

// PathDouUA is the registered method+path for the DOU.ua debug fetch.
const PathDouUA = "POST /debug/collectors/dou_ua"

// PathArbeitnow is the registered method+path for the arbeitnow debug fetch.
// The API has no query axis, so the POST body "q" is ignored; "limit" caps kept jobs,
// which also caps the detail + apply fetches behind them.
const PathArbeitnow = "POST /debug/collectors/arbeitnow"

// HTTPHandler wires debug routes on a ServeMux (omg-bo style: handler.go + registerRoutes + one file per route).
type HTTPHandler struct {
	mux   *http.ServeMux
	chain http.Handler
	log   zerolog.Logger

	europeRemotely         collectors.Collector
	workingNomads          collectors.Collector
	himalayas              collectors.Collector
	builtin                collectors.Collector
	remotifyEurope         collectors.Collector
	remotehunt             collectors.Collector
	remoteOK               collectors.Collector
	weWorkRemotely         collectors.Collector
	wellfound              collectors.Collector
	vueJobs                collectors.Collector
	golangCafe             collectors.Collector
	echojobs               collectors.Collector
	douUA                  collectors.Collector
	arbeitnow              collectors.Collector
	workingNomadsConcrete  *workingnomads.WorkingNomads
	europeRemotelyConcrete *europeremotely.EuropeRemotely
	himalayasConcrete      *himalayas.Himalayas
	builtinConcrete        *builtin.BuiltIn
	remotifyEuropeConcrete *remotifyeurope.RemotifyEurope
	remotehuntConcrete     *remotehunt.RemoteHunt
	wellfoundConcrete      *wellfound.Wellfound
	vueJobsConcrete        *vuejobs.VueJobs
	golangCafeConcrete     *golangcafe.GolangCafe
	echojobsConcrete       *echojobs.Echojobs
	douUAConcrete          *dou.Dou
	arbeitnowConcrete      *arbeitnow.Arbeitnow
	considerBoards         map[string]*consider.Board
	getroBoards            map[string]*getro.Board
}

// NewHTTPHandler returns a handler with GET /health and POST /debug/collectors/* registered.
// europeRemotely, workingNomads, and builtin must not be nil; himalayas may be nil (route returns 500).
// Concrete types may be nil (tests); when set, POST bodies can override per-source settings without mutating bootstrap.
// remotehuntColl, remoteOKColl, echojobsColl and arbeitnowColl may be nil (their routes then return 500);
// arbeitnow is nil when JOBHOUND_COLLECTOR_ARBEITNOW_DISABLED is set;
// echojobs is nil when no rod fetcher was built or JOBHOUND_COLLECTOR_ECHOJOBS_DISABLED is set.
// considerBoards and getroBoards may be nil; this constructor does not build boards. log is the binary root logger (e.g. from logging.NewRoot); use zerolog.Nop() in tests.
func NewHTTPHandler(
	europeRemotely, workingNomads, himalayasColl, builtinColl collectors.Collector,
	remotifyEuropeColl, weWorkRemotelyColl, wellfoundColl, vueJobsColl, golangCafeColl, douUAColl collectors.Collector,
	remotehuntColl, remoteOKColl, echojobsColl, arbeitnowColl collectors.Collector,
	workingNomadsConcrete *workingnomads.WorkingNomads,
	europeRemotelyConcrete *europeremotely.EuropeRemotely,
	himalayasConcrete *himalayas.Himalayas,
	builtinConcrete *builtin.BuiltIn,
	remotifyEuropeConcrete *remotifyeurope.RemotifyEurope,
	wellfoundConcrete *wellfound.Wellfound,
	vueJobsConcrete *vuejobs.VueJobs,
	golangCafeConcrete *golangcafe.GolangCafe,
	douUAConcrete *dou.Dou,
	remotehuntConcrete *remotehunt.RemoteHunt,
	echojobsConcrete *echojobs.Echojobs,
	arbeitnowConcrete *arbeitnow.Arbeitnow,
	log zerolog.Logger,
	considerBoards map[string]*consider.Board,
	getroBoards map[string]*getro.Board,
) *HTTPHandler {
	h := &HTTPHandler{
		mux:                    http.NewServeMux(),
		log:                    log,
		europeRemotely:         europeRemotely,
		workingNomads:          workingNomads,
		himalayas:              himalayasColl,
		builtin:                builtinColl,
		remotifyEurope:         remotifyEuropeColl,
		remotehunt:             remotehuntColl,
		remoteOK:               remoteOKColl,
		weWorkRemotely:         weWorkRemotelyColl,
		wellfound:              wellfoundColl,
		vueJobs:                vueJobsColl,
		golangCafe:             golangCafeColl,
		echojobs:               echojobsColl,
		douUA:                  douUAColl,
		arbeitnow:              arbeitnowColl,
		workingNomadsConcrete:  workingNomadsConcrete,
		europeRemotelyConcrete: europeRemotelyConcrete,
		himalayasConcrete:      himalayasConcrete,
		builtinConcrete:        builtinConcrete,
		remotifyEuropeConcrete: remotifyEuropeConcrete,
		remotehuntConcrete:     remotehuntConcrete,
		wellfoundConcrete:      wellfoundConcrete,
		vueJobsConcrete:        vueJobsConcrete,
		golangCafeConcrete:     golangCafeConcrete,
		echojobsConcrete:       echojobsConcrete,
		douUAConcrete:          douUAConcrete,
		arbeitnowConcrete:      arbeitnowConcrete,
		considerBoards:         considerBoards,
		getroBoards:            getroBoards,
	}
	h.registerRoutes()
	h.chain = logging.RequestIDMiddleware(h.mux)
	return h
}

func (h *HTTPHandler) registerRoutes() {
	h.mux.HandleFunc("GET /health", h.health)
	h.mux.HandleFunc(PathEuropeRemotely, h.postEuropeRemotely)
	h.mux.HandleFunc(PathWorkingNomads, h.postWorkingNomads)
	h.mux.HandleFunc(PathHimalayas, h.postHimalayas)
	h.mux.HandleFunc(PathBuiltin, h.postBuiltin)
	h.mux.HandleFunc(PathRemotifyEurope, h.postRemotifyEurope)
	h.mux.HandleFunc(PathRemotehunt, h.postRemotehunt)
	h.mux.HandleFunc(PathRemoteOK, h.postRemoteOK)
	h.mux.HandleFunc(PathWeWorkRemotely, h.postWeWorkRemotely)
	h.mux.HandleFunc(PathWellfound, h.postWellfound)
	h.mux.HandleFunc(PathVueJobs, h.postVueJobs)
	h.mux.HandleFunc(PathGolangCafe, h.postGolangCafe)
	h.mux.HandleFunc(PathEchojobs, h.postEchojobs)
	h.mux.HandleFunc(PathConsider, h.postConsider)
	h.mux.HandleFunc(PathGetro, h.postGetro)
	h.mux.HandleFunc(PathDouUA, h.postDouUA)
	h.mux.HandleFunc(PathArbeitnow, h.postArbeitnow)
}

// ServeHTTP applies request-id middleware then dispatches to registered routes.
func (h *HTTPHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.chain.ServeHTTP(w, r)
}
