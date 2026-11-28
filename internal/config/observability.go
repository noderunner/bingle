package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Debug holds the settings that make a verbose server readable, and the two
// that are for development only.
type Debug struct {
	// Games limits the per-move debug lines to these game families
	// (BINGLE_DEBUG_GAMES, comma separated). Empty means every game: debug
	// across two dozen games is a firehose, which is what this narrows.
	Games []string
	// Room logs everything about one room whatever the level
	// (BINGLE_DEBUG_ROOM), for chasing a single report.
	Room string
	// Secrets puts full positions in the debug lines instead of the public
	// view (BINGLE_DEBUG_SECRETS). **Development only**: a position carries
	// committed dice, hidden hands and RNG state.
	Secrets bool
	// Paranoid makes the move funnel check the engine against itself after
	// every move (BINGLE_PARANOID). **Development and CI only**: it runs
	// Legal a second time on every move.
	Paranoid bool
	// Dir is where repro bundles are written (BINGLE_DEBUG_DIR); empty
	// writes none. A bundle is the full position, secrets and all, which is
	// what makes it reproduce — so it goes to a directory and never to the
	// log stream.
	Dir string
}

// loadMetrics reads the private listener's settings. The listener is on the
// loopback interface by default; putting it anywhere a network can reach
// means a token, because everything it serves — which games are being played,
// how busy the server is, and from later stages the health page — would
// otherwise be readable by anyone who can reach the port.
func loadMetrics(cfg *Config) error {
	if v, ok := os.LookupEnv("BINGLE_METRICS_ADDR"); ok {
		cfg.MetricsAddr = strings.TrimSpace(v)
	}
	if tok := strings.TrimSpace(os.Getenv("BINGLE_METRICS_TOKEN")); tok != "" {
		if len(tok) < minMetricsToken {
			return fmt.Errorf("config: BINGLE_METRICS_TOKEN must be at least %d characters", minMetricsToken)
		}
		cfg.MetricsToken = NewSecret(tok)
	}
	if cfg.MetricsAddr == "" {
		if cfg.MetricsToken.Set() {
			return fmt.Errorf("config: BINGLE_METRICS_TOKEN needs BINGLE_METRICS_ADDR (there is no listener to protect)")
		}
		return nil
	}
	local, err := LoopbackAddr(cfg.MetricsAddr)
	if err != nil {
		return fmt.Errorf("config: BINGLE_METRICS_ADDR: %w", err)
	}
	if !local && !cfg.MetricsToken.Set() {
		return fmt.Errorf("config: BINGLE_METRICS_ADDR is %q, which is not on this machine's loopback interface, so BINGLE_METRICS_TOKEN must be set: everything that listener serves would otherwise be readable by anyone who can reach the port", cfg.MetricsAddr)
	}
	return nil
}

// minMetricsToken is the shortest bearer token worth having; a short one is a
// guessable one.
const minMetricsToken = 16

// loadMetricsDB reads where the metrics history is kept.
func loadMetricsDB(cfg *Config) error {
	cfg.MetricsDB = filepath.Join(filepath.Dir(cfg.DBPath), defaultMetricsDBName)
	if v, ok := os.LookupEnv("BINGLE_METRICS_DB"); ok {
		cfg.MetricsDB = strings.TrimSpace(v)
	}
	return nil
}

// loadJournal reads the slow-request journal's settings. The journal is on by
// default, because a request nobody can explain is the thing it exists to
// explain; what it costs is one pooled slice per request.
func loadJournal(cfg *Config) error {
	if v := strings.TrimSpace(os.Getenv("BINGLE_SLOW_REQUEST")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < 0 {
			return fmt.Errorf("config: BINGLE_SLOW_REQUEST must be a duration such as 250ms or 2s (0 turns the journal off), got %q", v)
		}
		cfg.SlowRequest = d
	}
	return nil
}

// loadMetricsHistory reads how often the metrics are sampled and for how
// long, and whether browsers report their errors.
func loadMetricsHistory(cfg *Config) error {
	if v := strings.TrimSpace(os.Getenv("BINGLE_METRICS_SAMPLE")); v != "" {
		d, err := time.ParseDuration(v)
		switch {
		case err != nil || d < 0:
			return fmt.Errorf("config: BINGLE_METRICS_SAMPLE must be a duration such as 5m (0 keeps no history), got %q", v)
		case d > 0 && d < minMetricsSample:
			return fmt.Errorf("config: BINGLE_METRICS_SAMPLE is %s, which is less than %s: the history is written to disk, and below that it stops being history and becomes a second scrape loop", d, minMetricsSample)
		}
		cfg.MetricsSample = d
	}
	if v, ok := os.LookupEnv("BINGLE_CLIENT_ERRORS"); ok && strings.TrimSpace(v) != "" {
		on, err := parseBool("BINGLE_CLIENT_ERRORS", v)
		if err != nil {
			return err
		}
		cfg.ClientErrors = on
	}
	if v := strings.TrimSpace(os.Getenv("BINGLE_METRICS_RETAIN_DAYS")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return fmt.Errorf("config: BINGLE_METRICS_RETAIN_DAYS must be a non-negative integer (0 keeps everything at full resolution), got %q", v)
		}
		cfg.MetricsRetainDays = n
	}
	return nil
}

// loadDebug reads the debug settings. The two development-only ones are
// refused rather than ignored when they are set to something that is not a
// plain on or off, because switching them on by accident in production is
// exactly what their documentation warns about.
func loadDebug(cfg *Config) error {
	for _, part := range strings.Split(os.Getenv("BINGLE_DEBUG_GAMES"), ",") {
		if g := strings.ToLower(strings.TrimSpace(part)); g != "" {
			cfg.Debug.Games = append(cfg.Debug.Games, g)
		}
	}
	cfg.Debug.Dir = strings.TrimSpace(os.Getenv("BINGLE_DEBUG_DIR"))
	if v := strings.TrimSpace(os.Getenv("BINGLE_DEBUG_ROOM")); v != "" {
		if !roomCodeish.MatchString(v) {
			return fmt.Errorf("config: BINGLE_DEBUG_ROOM: %q is not a room code", v)
		}
		cfg.Debug.Room = strings.ToUpper(v)
	}
	for name, dst := range map[string]*bool{
		"BINGLE_DEBUG_SECRETS": &cfg.Debug.Secrets,
		"BINGLE_PARANOID":      &cfg.Debug.Paranoid,
	} {
		on, err := parseBool(name, os.Getenv(name))
		if err != nil {
			return err
		}
		*dst = on
	}
	return nil
}

// roomCodeish is what a room code looks like: letters and digits, and short.
var roomCodeish = regexp.MustCompile(`^[A-Za-z0-9]{4,12}$`)
