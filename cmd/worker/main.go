// Command worker runs the Temporal worker: registers ingest, job retention, profile runs, enrich, and companies.
package main

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/andrewmysliuk/jobhound_core/internal/collectors"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/arbeitnow"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/archgee"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/archinect"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/ats/ashby"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/ats/greenhouse"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/ats/lever"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/baunetz"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/bdla"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/bestjobs"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/bootstrap"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/builtin"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/competitionline"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/dezeen"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/dou"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/echojobs"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/ejobs"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/europeremotely"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/golangcafe"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/himalayas"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/hipo"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/landscapeinstitute"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/remotehunt"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/remoteok"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/remotifyeurope"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/riba"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/sourceids"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/vuejobs"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/wellfound"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/weworkremotely"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/workingnomads"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/worldarchitects"
	"github.com/andrewmysliuk/jobhound_core/internal/companies"
	companiesimpl "github.com/andrewmysliuk/jobhound_core/internal/companies/impl"
	companiesstorage "github.com/andrewmysliuk/jobhound_core/internal/companies/storage"
	companies_workflows "github.com/andrewmysliuk/jobhound_core/internal/companies/workflows"
	"github.com/andrewmysliuk/jobhound_core/internal/config"
	enrichimpl "github.com/andrewmysliuk/jobhound_core/internal/enrich/impl"
	enrichstorage "github.com/andrewmysliuk/jobhound_core/internal/enrich/storage"
	enrich_workflows "github.com/andrewmysliuk/jobhound_core/internal/enrich/workflows"
	enrich_activities "github.com/andrewmysliuk/jobhound_core/internal/enrich/workflows/activities"
	"github.com/andrewmysliuk/jobhound_core/internal/ingest"
	ingest_workflows "github.com/andrewmysliuk/jobhound_core/internal/ingest/workflows"
	"github.com/andrewmysliuk/jobhound_core/internal/jobs"
	jobsstorage "github.com/andrewmysliuk/jobhound_core/internal/jobs/storage"
	jobs_workflows "github.com/andrewmysliuk/jobhound_core/internal/jobs/workflows"
	"github.com/andrewmysliuk/jobhound_core/internal/platform/logging"
	"github.com/andrewmysliuk/jobhound_core/internal/platform/pgsql"
	"github.com/andrewmysliuk/jobhound_core/internal/platform/temporalopts"
	profilesimpl "github.com/andrewmysliuk/jobhound_core/internal/profiles/impl"
	scoringimpl "github.com/andrewmysliuk/jobhound_core/internal/scoring/impl"
	scoringstorage "github.com/andrewmysliuk/jobhound_core/internal/scoring/storage"
	scoring_workflows "github.com/andrewmysliuk/jobhound_core/internal/scoring/workflows"
	scoring_activities "github.com/andrewmysliuk/jobhound_core/internal/scoring/workflows/activities"
	"github.com/redis/go-redis/v9"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
)

func main() {
	earlyLog := logging.NewRoot(config.DefaultLogLevel, config.DefaultLogFormat, "worker")
	cfg, err := config.LoadTemporalFromEnv()
	if err != nil {
		earlyLog.Error().Err(err).Msg("temporal config")
		os.Exit(1)
	}

	c, err := client.Dial(client.Options{
		HostPort:  cfg.Address,
		Namespace: cfg.Namespace,
	})
	if err != nil {
		earlyLog.Error().Err(err).Msg("temporal dial")
		os.Exit(1)
	}
	defer c.Close()

	w := worker.New(c, cfg.TaskQueue, temporalopts.DefaultWorkerOptions())

	appCfg, err := config.Load()
	if err != nil {
		earlyLog.Error().Err(err).Msg("config")
		os.Exit(1)
	}
	log := logging.NewRoot(appCfg.Logging.Level, appCfg.Logging.Format, "worker")

	var (
		jobsRepo              jobs.JobRepository
		jobsStore             *jobsstorage.Repository
		scoringRuns           *scoringstorage.Repository
		companiesSvc          *companiesimpl.Service
		enrichSvc             *enrichimpl.Service
		enrichRescore         enrich_activities.Rescorer
		ingestRedis           *ingest.RedisCoordinator
		ingestWatermarks      ingest.WatermarkStore
		ingestCollectors      map[string]collectors.Collector
		ingestExplicitRefresh bool
	)
	if strings.TrimSpace(appCfg.Database.URL) != "" {
		dbCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		gdb, err := pgsql.Open(dbCtx, appCfg.Database)
		cancel()
		if err != nil {
			log.Error().Err(err).Msg("database open")
			os.Exit(1)
		}
		getter := pgsql.NewGetter(gdb)
		jobsStore = jobsstorage.NewRepository(getter)
		jobsRepo = jobsStore
		scoringRuns = scoringstorage.NewRepository(getter)

		blocklist, err := companiesimpl.LoadBlocklist(appCfg.Companies.Dir)
		if err != nil {
			log.Error().Err(err).Str("dir", appCfg.Companies.Dir).Msg("companies blocklist")
			os.Exit(1)
		}
		companiesSvc = companiesimpl.New(
			companiesstorage.NewRepository(getter),
			jobsStore,
			blocklist,
			[]companies.CompanyBoardFetcher{
				&greenhouse.Client{},
				&lever.Client{},
				&ashby.Client{},
			},
			appCfg.Companies,
		)

		if appCfg.Enrich.Enabled {
			enrichSvc = enrichimpl.New(
				enrichstorage.NewRepository(getter),
				jobsRepo,
				&enrichimpl.BatchesClient{APIKey: appCfg.Enrich.APIKey, Model: appCfg.Enrich.Model},
				appCfg.Enrich.Model,
				appCfg.Enrich.MinDescriptionChars,
				appCfg.Enrich.WindowDays,
			)
			enrichRescore = scoringimpl.New(
				profilesimpl.NewFileStore(appCfg.ProfilesDir, sourceids.KnownSourceIDs()),
				scoringRuns,
				jobsRepo,
				nil,
				enrichSvc,
				nil,
			)
		}

		if ru := strings.TrimSpace(appCfg.Ingest.RedisURL); ru != "" {
			opt, err := redis.ParseURL(ru)
			if err != nil {
				log.Error().Err(err).Msg("redis url")
				os.Exit(1)
			}
			rdb := redis.NewClient(opt)
			defer func() { _ = rdb.Close() }()
			ingestRedis = ingest.NewRedisCoordinatorWithTTL(rdb, appCfg.Ingest.LockTTLSeconds, appCfg.Ingest.CooldownTTLSeconds)
			ingestWatermarks = ingest.NewGormWatermarkStore(getter)
			bootCtx, bcancel := context.WithTimeout(context.Background(), 2*time.Minute)
			collectorSet, err := bootstrap.MVPCollectors(bootCtx, nil, appCfg.DataDir, appCfg.BuiltinCollector, appCfg.HimalayasCollector, appCfg.EchojobsCollector, appCfg.ArbeitnowCollector, appCfg.Browser, appCfg.EuropeRemotely)
			bcancel()
			if err != nil {
				log.Error().Err(err).Msg("collectors bootstrap")
				os.Exit(1)
			}
			ingestCollectors = ingestCollectorMap(collectorSet)
			ingestExplicitRefresh = appCfg.Ingest.ExplicitRefresh
		}
	}
	jobs_workflows.RegisterRetention(w, jobs_workflows.RetentionWorkerDeps{
		Jobs:             jobsRepo,
		Log:              log,
		JobRetentionDays: appCfg.JobRetentionDays,
	})
	ingest_workflows.Register(w, ingest_workflows.WorkerDeps{
		Redis:                  ingestRedis,
		Jobs:                   jobsRepo,
		Watermarks:             ingestWatermarks,
		Collectors:             ingestCollectors,
		DefaultExplicitRefresh: ingestExplicitRefresh,
		Log:                    log,
	})
	var scoreVerdicts scoring_activities.VerdictLookup
	if enrichSvc != nil {
		scoreVerdicts = enrichSvc
	}
	scoring_workflows.New(w, scoring_workflows.Deps{
		Profiles: profilesimpl.NewFileStore(appCfg.ProfilesDir, sourceids.KnownSourceIDs()),
		Runs:     scoringRuns,
		Jobs:     jobsRepo,
		Verdicts: scoreVerdicts,
		Log:      log,
	})
	enrich_workflows.New(w, enrich_workflows.Deps{
		Enrich:  enrichSvc,
		Rescore: enrichRescore,
		Log:     log,
	})
	companies_workflows.New(w, companies_workflows.Deps{
		Companies: companiesSvc,
		Jobs:      jobsRepo,
		Runs:      scoringRuns,
		Log:       log,
	})

	if jobsRepo != nil && config.LoadJobRetentionScheduleUpsertFromEnv() {
		schedCtx, scancel := context.WithTimeout(context.Background(), 30*time.Second)
		err := jobs_workflows.EnsureJobRetentionSchedule(schedCtx, c, cfg.TaskQueue)
		scancel()
		if err != nil {
			log.Warn().Err(err).Msg("job retention schedule (worker continues; use Temporal UI/CLI or bin/retention run)")
		}
	}

	log.Info().
		Str("task_queue", cfg.TaskQueue).
		Str("namespace", cfg.Namespace).
		Str("address", cfg.Address).
		Msg("polling")
	if err := w.Run(worker.InterruptCh()); err != nil {
		log.Error().Err(err).Msg("worker")
		os.Exit(1)
	}
}

// ingestCollectorMap keys are the collectors this process built.
// himalayas is omitted when nil; golang_cafe and echojobs are omitted when the rod fetcher is nil
// (echojobs also when JOBHOUND_COLLECTOR_ECHOJOBS_DISABLED is set).
// arbeitnow is omitted when JOBHOUND_COLLECTOR_ARBEITNOW_DISABLED is set.
// set.ConsiderBoards and set.GetroBoards are keyed by Name(); a nil collector in either slice is skipped.
func ingestCollectorMap(set bootstrap.Collectors) map[string]collectors.Collector {
	m := map[string]collectors.Collector{
		ingest.NormalizeSourceID(europeremotely.SourceName):     set.EuropeRemotely,
		ingest.NormalizeSourceID(workingnomads.SourceName):      set.WorkingNomads,
		ingest.NormalizeSourceID(builtin.SourceName):            set.BuiltIn,
		ingest.NormalizeSourceID(remotifyeurope.SourceName):     set.RemotifyEurope,
		ingest.NormalizeSourceID(remotehunt.SourceName):         set.RemoteHunt,
		ingest.NormalizeSourceID(remoteok.SourceName):           set.RemoteOK,
		ingest.NormalizeSourceID(weworkremotely.SourceName):     set.WeWorkRemotely,
		ingest.NormalizeSourceID(wellfound.SourceName):          set.Wellfound,
		ingest.NormalizeSourceID(vuejobs.SourceName):            set.VueJobs,
		ingest.NormalizeSourceID(bestjobs.SourceName):           set.BestJobs,
		ingest.NormalizeSourceID(hipo.SourceName):               set.Hipo,
		ingest.NormalizeSourceID(ejobs.SourceName):              set.Ejobs,
		ingest.NormalizeSourceID(dezeen.SourceName):             set.Dezeen,
		ingest.NormalizeSourceID(riba.SourceName):               set.Riba,
		ingest.NormalizeSourceID(landscapeinstitute.SourceName): set.LandscapeInstitute,
		ingest.NormalizeSourceID(archgee.SourceName):            set.Archgee,
		ingest.NormalizeSourceID(archinect.SourceName):          set.Archinect,
		ingest.NormalizeSourceID(competitionline.SourceName):    set.Competitionline,
		ingest.NormalizeSourceID(baunetz.SourceName):            set.Baunetz,
		ingest.NormalizeSourceID(bdla.SourceName):               set.Bdla,
		ingest.NormalizeSourceID(worldarchitects.SourceName):    set.WorldArchitects,
		ingest.NormalizeSourceID(dou.SourceName):                set.Dou,
	}
	if set.Himalayas != nil {
		m[ingest.NormalizeSourceID(himalayas.SourceName)] = set.Himalayas
	}
	if set.GolangCafe != nil {
		m[ingest.NormalizeSourceID(golangcafe.SourceName)] = set.GolangCafe
	}
	if set.Echojobs != nil {
		m[ingest.NormalizeSourceID(echojobs.SourceName)] = set.Echojobs
	}
	if set.Arbeitnow != nil {
		m[ingest.NormalizeSourceID(arbeitnow.SourceName)] = set.Arbeitnow
	}
	for _, c := range set.ConsiderBoards {
		if c == nil {
			continue
		}
		m[ingest.NormalizeSourceID(c.Name())] = c
	}
	for _, c := range set.GetroBoards {
		if c == nil {
			continue
		}
		m[ingest.NormalizeSourceID(c.Name())] = c
	}
	return m
}
