package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// EnvEuropeRemotelyProxy is an HTTP CONNECT proxy used only for euremotejobs.com.
// Empty dials directly. make docker-up sets http://host.docker.internal:18080 in Compose
// and listens on the host with cmd/ipv6proxy.
const EnvEuropeRemotelyProxy = "JOBHOUND_EUROPE_REMOTELY_PROXY"

// EnvEuropeRemotelyMinIntervalMS is the smallest gap between two requests to the site,
// in milliseconds. 0 turns pacing off.
const EnvEuropeRemotelyMinIntervalMS = "JOBHOUND_EUROPE_REMOTELY_MIN_INTERVAL_MS"

// EnvEuropeRemotelyCooldownMS is how long to hold off after the site answers 429.
const EnvEuropeRemotelyCooldownMS = "JOBHOUND_EUROPE_REMOTELY_COOLDOWN_MS"

// The site sits behind a Cloudflare rate limit that answers error 1015 with
// Retry-After: 10. One ingest run opens a lane per profile query, and each lane reads
// a detail page per job, so the lanes have to share one paced request stream or the
// burst trips the limit. Measured: 2 req/s still trips it, so the default stays under
// one per second. A lane reads 11–17 cards per feed page, so a run costs ~2 minutes.
const (
	defaultEuropeRemotelyMinInterval = 1200 * time.Millisecond
	defaultEuropeRemotelyCooldown    = 30 * time.Second
)

// EuropeRemotelyConfig is the Europe Remotely collector's env-backed settings.
type EuropeRemotelyConfig struct {
	// ProxyURL is an HTTP proxy URL (http://host:port). Empty means a direct connection.
	ProxyURL string
	// MinInterval is the smallest gap between two requests to the site. 0 disables pacing.
	MinInterval time.Duration
	// Cooldown is the pause after a 429 before the next request goes out.
	Cooldown time.Duration
}

// LoadEuropeRemotelyFromEnv reads JOBHOUND_EUROPE_REMOTELY_*.
func LoadEuropeRemotelyFromEnv() EuropeRemotelyConfig {
	cfg := EuropeRemotelyConfig{
		ProxyURL:    strings.TrimSpace(os.Getenv(EnvEuropeRemotelyProxy)),
		MinInterval: defaultEuropeRemotelyMinInterval,
		Cooldown:    defaultEuropeRemotelyCooldown,
	}
	if v := strings.TrimSpace(os.Getenv(EnvEuropeRemotelyMinIntervalMS)); v != "" {
		if ms, err := strconv.Atoi(v); err == nil && ms >= 0 {
			cfg.MinInterval = time.Duration(ms) * time.Millisecond
		}
	}
	if v := strings.TrimSpace(os.Getenv(EnvEuropeRemotelyCooldownMS)); v != "" {
		if ms, err := strconv.Atoi(v); err == nil && ms > 0 {
			cfg.Cooldown = time.Duration(ms) * time.Millisecond
		}
	}
	return cfg
}
