package config

// Epic 008 (manual-search-workflow) adds no new JOBHOUND_* keys — see specs/008-manual-search-workflow/contracts/environment.md.
// Epic 010 (observability): JOBHOUND_LOG_LEVEL, JOBHOUND_LOG_FORMAT — see specs/010-observability/contracts/environment.md.

// Config is the single place for env-backed application and infrastructure settings.
// Use Load() in cmd/* and pass nested structs (e.g. Database) into internal packages;
// do not scatter os.Getenv across feature modules — add fields and parsing here instead.
type Config struct {
	Database Database
	API      API
	Ingest   Ingest
	Logging  Logging
	// DataDir is the directory containing countries.json (see EnvDataDir). Empty means use "data" relative to the process working directory.
	DataDir string
	// ProfilesDir is the directory of search-profile YAML (see EnvProfilesDir). Empty env means DefaultProfilesDir.
	ProfilesDir string
	// JobRetentionDays is the retention window in days (see EnvJobRetentionDays). Default is DefaultJobRetentionDays.
	JobRetentionDays int
	// DebugHTTPAddr enables cmd/agent local debug HTTP when non-empty (see EnvDebugHTTPAddr); flag -debug-http-addr overrides.
	DebugHTTPAddr string
	// HimalayasCollector configures the Himalayas JSON collector (005-job-collectors).
	HimalayasCollector HimalayasCollectorConfig
	// BuiltinCollector configures the Built In remote listing collector (005-job-collectors).
	BuiltinCollector BuiltinCollectorConfig
	// EchojobsCollector configures the rod-backed echojobs lane collector (005-job-collectors).
	EchojobsCollector EchojobsCollectorConfig
	// ArbeitnowCollector configures the arbeitnow job-board API collector (005-job-collectors).
	ArbeitnowCollector ArbeitnowCollectorConfig
	// Browser configures Tier-3 headless document fetch (005-job-collectors / browserfetch); Enabled defaults true (JOBHOUND_BROWSER_ENABLED=0 to opt out).
	Browser BrowserConfig
	// EuropeRemotely configures the euremotejobs.com collector (optional outbound proxy).
	EuropeRemotely EuropeRemotelyConfig
	// Enrich configures the Anthropic batch client. Enabled is false when the API key is empty.
	Enrich Enrich
	// Companies configures the company registry and ATS poll settings.
	Companies Companies
}

// Load reads supported environment variables into Config.
// For Temporal (worker / client), call LoadTemporalFromEnv separately — it enforces a required address.
// A non-positive JOBHOUND_JOB_RETENTION_DAYS is an error. Callers pass JobRetentionDays into the retention cutoff.
// An empty JOBHOUND_ANTHROPIC_API_KEY disables enrich and ignores JOBHOUND_ENRICH_MODEL.
// A set key with an empty model is an error.
// JOBHOUND_ENRICH_MIN_DESCRIPTION_CHARS empty or 0 uses enrich/schema.MinDescriptionChars; negative is an error.
// JOBHOUND_ENRICH_WINDOW_DAYS empty or 0 uses enrich/schema.WindowDays; negative is an error.
// Non-positive company poll / concurrency / resolve-retry integers are an error.
func Load() (Config, error) {
	days, err := loadJobRetentionDaysFromEnv()
	if err != nil {
		return Config{}, err
	}
	enrich, err := loadEnrichFromEnv()
	if err != nil {
		return Config{}, err
	}
	companies, err := loadCompaniesFromEnv()
	if err != nil {
		return Config{}, err
	}
	return Config{
		Database:           LoadDatabaseFromEnv(),
		API:                LoadAPIFromEnv(),
		Ingest:             LoadIngestFromEnv(),
		Logging:            LoadLoggingFromEnv(),
		DataDir:            loadDataDirFromEnv(),
		ProfilesDir:        loadProfilesDirFromEnv(),
		JobRetentionDays:   days,
		DebugHTTPAddr:      loadDebugHTTPAddrFromEnv(),
		HimalayasCollector: LoadHimalayasCollectorFromEnv(),
		BuiltinCollector:   LoadBuiltinCollectorFromEnv(),
		EchojobsCollector:  LoadEchojobsCollectorFromEnv(),
		ArbeitnowCollector: LoadArbeitnowCollectorFromEnv(),
		Browser:            LoadBrowserFromEnv(),
		EuropeRemotely:     LoadEuropeRemotelyFromEnv(),
		Enrich:             enrich,
		Companies:          companies,
	}, nil
}
