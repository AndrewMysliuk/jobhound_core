package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// arbeitnow collector env (specs/005-job-collectors/contracts/environment.md).
const (
	EnvCollectorArbeitnowDisabled            = "JOBHOUND_COLLECTOR_ARBEITNOW_DISABLED"
	EnvCollectorArbeitnowMaxPages            = "JOBHOUND_COLLECTOR_ARBEITNOW_MAX_PAGES"
	EnvCollectorArbeitnowInterRequestDelayMS = "JOBHOUND_COLLECTOR_ARBEITNOW_INTER_REQUEST_DELAY_MS"
	EnvCollectorArbeitnowKeywords            = "JOBHOUND_COLLECTOR_ARBEITNOW_KEYWORDS"
	EnvCollectorArbeitnowFetchDetail         = "JOBHOUND_COLLECTOR_ARBEITNOW_FETCH_DETAIL"

	defaultCollectorArbeitnowMaxPages = 0
)

// ArbeitnowCollectorConfig toggles and caps the arbeitnow job-board API collector
// (internal/collectors/arbeitnow). The API has no search parameter, so the whole feed
// arrives every run and Keywords is what keeps irrelevant rows out of the paid enrich stage.
type ArbeitnowCollectorConfig struct {
	Disabled bool
	// MaxPages: 0 → collector default; -1 → unlimited; >0 → cap.
	MaxPages int
	// InterRequestDelay is the pause after each request; negative means no delay.
	InterRequestDelay time.Duration
	// Keywords overrides the collector's relevance prefilter allow set.
	// Empty means the collector default list.
	Keywords []string
	// FetchDetail off → list-only rows: no hiring country and no apply URL.
	FetchDetail bool
}

// LoadArbeitnowCollectorFromEnv reads JOBHOUND_COLLECTOR_ARBEITNOW_* variables.
// JOBHOUND_COLLECTOR_ARBEITNOW_KEYWORDS is a comma-separated list.
// JOBHOUND_COLLECTOR_ARBEITNOW_FETCH_DETAIL defaults to on; set 0/false/no/off to opt out.
func LoadArbeitnowCollectorFromEnv() ArbeitnowCollectorConfig {
	cfg := ArbeitnowCollectorConfig{
		MaxPages:    defaultCollectorArbeitnowMaxPages,
		FetchDetail: true,
	}
	if v := strings.TrimSpace(os.Getenv(EnvCollectorArbeitnowDisabled)); v != "" {
		switch strings.ToLower(v) {
		case "1", "true", "yes", "on":
			cfg.Disabled = true
		}
	}
	if v := strings.TrimSpace(os.Getenv(EnvCollectorArbeitnowMaxPages)); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.MaxPages = n
		}
	}
	if v := strings.TrimSpace(os.Getenv(EnvCollectorArbeitnowInterRequestDelayMS)); v != "" {
		if ms, err := strconv.Atoi(v); err == nil {
			if ms <= 0 {
				// An explicit 0 means "no delay"; the collector reads 0 as "use my default".
				cfg.InterRequestDelay = -1
			} else {
				cfg.InterRequestDelay = time.Duration(ms) * time.Millisecond
			}
		}
	}
	if v := strings.TrimSpace(os.Getenv(EnvCollectorArbeitnowKeywords)); v != "" {
		for _, part := range strings.Split(v, ",") {
			if kw := strings.TrimSpace(part); kw != "" {
				cfg.Keywords = append(cfg.Keywords, kw)
			}
		}
	}
	if v := strings.TrimSpace(os.Getenv(EnvCollectorArbeitnowFetchDetail)); v != "" {
		switch strings.ToLower(v) {
		case "0", "false", "no", "off":
			cfg.FetchDetail = false
		}
	}
	return cfg
}
