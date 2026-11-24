package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// echojobs collector env (specs/005-job-collectors/contracts/environment.md).
const (
	EnvCollectorEchojobsDisabled              = "JOBHOUND_COLLECTOR_ECHOJOBS_DISABLED"
	EnvCollectorEchojobsInterRequestDelayMS   = "JOBHOUND_COLLECTOR_ECHOJOBS_INTER_REQUEST_DELAY_MS"
	EnvCollectorEchojobsMaxDetails            = "JOBHOUND_COLLECTOR_ECHOJOBS_MAX_DETAILS"
	defaultCollectorEchojobsInterRequestDelay = 1500 * time.Millisecond
	defaultCollectorEchojobsMaxDetails        = 0
)

// EchojobsCollectorConfig toggles and caps the echojobs lane collector (internal/collectors/echojobs).
// The source is rod-backed: it also needs JOBHOUND_BROWSER_ENABLED (default on).
type EchojobsCollectorConfig struct {
	Disabled bool
	// InterRequestDelay is the pause after each browser load; negative means no delay.
	InterRequestDelay time.Duration
	// MaxDetails: 0 → collector default; -1 → unlimited; >0 → cap on detail fetches per lane.
	MaxDetails int
}

// LoadEchojobsCollectorFromEnv reads JOBHOUND_COLLECTOR_ECHOJOBS_* variables.
func LoadEchojobsCollectorFromEnv() EchojobsCollectorConfig {
	cfg := EchojobsCollectorConfig{
		InterRequestDelay: defaultCollectorEchojobsInterRequestDelay,
		MaxDetails:        defaultCollectorEchojobsMaxDetails,
	}
	if v := strings.TrimSpace(os.Getenv(EnvCollectorEchojobsDisabled)); v != "" {
		switch strings.ToLower(v) {
		case "1", "true", "yes", "on":
			cfg.Disabled = true
		}
	}
	if v := strings.TrimSpace(os.Getenv(EnvCollectorEchojobsInterRequestDelayMS)); v != "" {
		if ms, err := strconv.Atoi(v); err == nil {
			if ms <= 0 {
				// An explicit 0 means "no delay"; the collector reads 0 as "use my default".
				cfg.InterRequestDelay = -1
			} else {
				cfg.InterRequestDelay = time.Duration(ms) * time.Millisecond
			}
		}
	}
	if v := strings.TrimSpace(os.Getenv(EnvCollectorEchojobsMaxDetails)); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.MaxDetails = n
		}
	}
	return cfg
}
