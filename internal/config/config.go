// Package config loads bingle's runtime configuration from the environment.
package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	// The default bind is **loopback**, not every interface.
	//
	// It used to be ":8080". The secure-connection rule
	// (docs/history/auth-and-accounts-plan.md, section 2) exempts a bind only
	// this machine can reach, and the one bind nobody chose must be the one
	// the rule exempts — otherwise `./bin/bingle` with nothing configured
	// would refuse to start, which is the opposite of what the plan is for.
	//
	// So bingle out of the box is a server for the machine it is on. Making
	// it reachable is now a deliberate act, and that act comes with a
	// certificate: see loadTransport.
	defaultAddr   = "127.0.0.1:8080"
	defaultDBPath = "./bingle.db"

	// With automatic certificates bingle takes the standard ports: the
	// certificate authority validates over 80 and 443.
	defaultTLSAddr  = ":443"
	defaultHTTPAddr = ":80"

	// defaultLogFormat and the format it is checked against are the formats
	// internal/logging builds a handler for.
	defaultLogFormat = "text"

	// The private listener for metrics: loopback, and a port in the range
	// Prometheus' own exporters use.
	defaultMetricsAddr = "127.0.0.1:9095"

	// The metrics database, beside the game database.
	defaultMetricsDBName = "bingle-metrics.db"

	// A quarter of a second: past what anybody calls instant, and well short
	// of what anybody calls broken.
	defaultSlowRequest = 250 * time.Millisecond
	defaultGuestIdle   = 90 * 24 * time.Hour

	// Five minutes: history that survives into the backup, not a time-series
	// database. A scraper reads /metrics as often as it likes regardless.
	defaultMetricsSample = 5 * time.Minute
	// A fortnight at five-minute resolution is enough to see what happened
	// and short enough to stay small.
	defaultMetricsRetainDays = 14
	// The shortest interval worth allowing: below this the history stops
	// being history and starts being a second scrape loop.
	minMetricsSample = 10 * time.Second
)

// Config holds bingle's runtime configuration.
type Config struct {
	Addr    string
	DBPath  string
	TLSCert string
	TLSKey  string
	// Brand is what this instance calls itself, and its icon.
	Brand Brand
	// RetentionDays deletes games nobody has touched for that many days
	// (0 = keep everything, the default).
	RetentionDays int
	// PublicURL is the base URL players on other networks reach the server
	// by, such as "https://games.example.com" (BINGLE_PUBLIC_URL). Invite
	// links are built from it; empty means the address a request came to is
	// used.
	PublicURL string

	// TLSDomains are the host names bingle gets and renews a Let's Encrypt
	// certificate for (BINGLE_TLS_DOMAIN, comma separated). Empty means no
	// automatic certificates. Cannot be combined with TLSCert and TLSKey.
	TLSDomains []string
	// TLSEmail (BINGLE_TLS_EMAIL, optional) is the contact address given to
	// the certificate authority, and also the address email notifications
	// are sent from.
	TLSEmail string
	// TLSCacheDir keeps the certificates and the account key between runs
	// (BINGLE_TLS_CACHE, default "certs" next to the database).
	TLSCacheDir string
	// HTTPAddr is the plain-HTTP listener that answers certificate
	// challenges and redirects to HTTPS (BINGLE_HTTP_ADDR, default ":80"; only
	// used with TLSDomains).
	HTTPAddr string
	// ACMEURL replaces the certificate authority's directory
	// (BINGLE_TLS_ACME_URL): the Let's Encrypt staging directory while
	// trying things out, which issues untrusted certificates but has far
	// higher limits.
	ACMEURL string
	// TLSSelfSigned generates and caches a certificate at startup
	// (BINGLE_TLS_SELFSIGNED), so "the connection must be secure" does not
	// make development and CI painful. A browser will not trust it.
	TLSSelfSigned bool
	// TrustProxy says a terminating proxy is in front of bingle
	// (BINGLE_TRUST_PROXY): bingle then serves plain HTTP, believes the
	// proxy's X-Forwarded-Proto and X-Forwarded-For, refuses any request that
	// arrives as http — and applies **no loopback exemption at all**, because
	// a proxy on the same host makes every request look local.
	TrustProxy bool
	// Dev turns on the deterministic development conveniences that later
	// stages of the auth plan add: a known admin password and API token
	// (BINGLE_DEV). It is refused unless the bind is loopback, because it is
	// a published admin account on anything else.
	Dev bool
	// GuestIdle is how long a guest key may go unused before it stops working
	// (BINGLE_GUEST_IDLE, "90d" by default; ADR 0067). The guest's history
	// stays, under its ID.
	GuestIdle time.Duration

	// Accounts (ADR 0068). Signup is "open" or "closed" (BINGLE_SIGNUP);
	// open still needs mail, without which nobody can sign up.
	Signup string
	// SessionIdle and SessionMax end a session unused that long, and any
	// session that old (BINGLE_SESSION_IDLE, BINGLE_SESSION_MAX: 14d, 90d).
	SessionIdle, SessionMax time.Duration
	// AdminHandle, AdminEmail and AdminPassword make the first administrator
	// of an empty server (BINGLE_ADMIN_HANDLE, BINGLE_ADMIN_EMAIL,
	// BINGLE_ADMIN_PASSWORD). The address defaults to the handle at the
	// public host; the password to bingle123 under BINGLE_DEV or on a
	// loopback bind (never behind a trusted proxy) and to a random one
	// printed once otherwise. It must be changed at the first sign-in.
	AdminHandle   string
	AdminEmail    string
	AdminPassword Secret
	// OIDC are the sign-in providers (BINGLE_OIDC_PROVIDERS and a
	// BINGLE_OIDC_<ID>_* block each; ADR 0070).
	OIDC []OIDCProvider
	// AuthMode is "hybrid" (guests play) or "closed" (members only)
	// (BINGLE_AUTH_MODE; ADR 0071).
	AuthMode string
	// CapsFile seeds the capabilities of a fresh database
	// (BINGLE_CAPS_FILE, bingle-capabilities.yaml by default; the built-in
	// defaults when there is no such file).
	CapsFile string
	// Packs is a directory of install packs, each a directory of its own,
	// read once at start-up (BINGLE_PACKS; ADR 0147). Empty means no packs.
	Packs string
	// ClientBuilds is a directory of the bingle-3d client's builds, a folder
	// for each version, read once at start-up (BINGLE_CLIENT_BUILDS; ADR
	// 0151). Empty means the server offers no client, and no menu for one.
	ClientBuilds string

	// HSTSSeconds, when above zero, adds a Strict-Transport-Security header of
	// that many seconds to HTTPS responses (BINGLE_TLS_HSTS_SECONDS). Off by
	// default: browsers refuse plain HTTP for the host while it is in force.
	HSTSSeconds int

	// LogLevel is how much the server says (BINGLE_LOG_LEVEL: debug, info,
	// warn or error; info by default). debug is the verbose mode: it adds a
	// line per request, per WebSocket and per move.
	LogLevel slog.Level
	// LogFormat is "text" (the default: key=value lines) or "json", one
	// object per line for a log collector (BINGLE_LOG_FORMAT).
	LogFormat string

	// MetricsAddr is the address of the private listener that serves
	// /metrics, and from later stages the health page and the journal
	// endpoints (BINGLE_METRICS_ADDR, default "127.0.0.1:9095"). Empty turns
	// all of it off. It is deliberately not the public listener: the public
	// site has no authentication of any kind, and metrics must not be on it.
	MetricsAddr string
	// MetricsDB is the database the slow-request journal (and, from Stage 5
	// of the observability plan, the metric history) is kept in
	// (BINGLE_METRICS_DB, default "bingle-metrics.db" beside the game
	// database). Empty keeps no history: the journal then logs its WARN line
	// and writes no row. It is a separate file so that measuring the server
	// never writes to the database being measured.
	MetricsDB string
	// MetricsSample is how often the metric history is written
	// (BINGLE_METRICS_SAMPLE, default 5m). Zero keeps no history, and the
	// metrics are still served live.
	MetricsSample time.Duration
	// MetricsRetainDays is how long five-minute samples are kept at full
	// resolution before they are compacted to hourly ones, then to daily
	// after a year (BINGLE_METRICS_RETAIN_DAYS, default 14). Zero keeps
	// everything at full resolution, which grows without bound.
	MetricsRetainDays int

	// SlowRequest is how slow a request has to be before the journal writes
	// it down (BINGLE_SLOW_REQUEST, default 250ms). Zero turns the journal
	// off, collector and all. A request the server failed is written down
	// however fast it was.
	SlowRequest time.Duration

	// ClientErrors mounts POST /api/client-error, where a browser reports
	// what went wrong in it (BINGLE_CLIENT_ERRORS, on by default; "off"
	// removes the route). It is the one observability route on the public
	// listener, because a browser has to be able to reach it.
	ClientErrors bool

	// Debug narrows the debug firehose and turns on the development-only
	// checks. See Debug.
	Debug Debug

	// MetricsToken is the bearer token the private listener requires
	// (BINGLE_METRICS_TOKEN). It is required when MetricsAddr is not on the
	// loopback interface, and optional when it is.
	MetricsToken Secret

	// Mail is the setup for email notifications (see Mail).
	Mail Mail

	// Translate is the translation service chat is translated by (see
	// Translate; ADR 0143).
	Translate Translate

	// BotLadder is when and how much the bots play for their own ratings
	// (see BotLadder; ADR 0160).
	BotLadder BotLadder
	// Batch holds the limits on practice batches (BINGLE_BATCH_*, ADR 0161).
	Batch BatchLimits
	// LiveCPUs (BINGLE_LIVE_CPUS) is how many CPUs background work (batches,
	// the bot ladder, match_bots, the training environments) leaves for live
	// play (ADR 0162). Zero is the default: a quarter of them, rounded up.
	LiveCPUs int

	// Connection shortens how game sockets are watched, for tests. It has no
	// environment variable, and zero values mean the normal times.
	Connection Connection

	// Changelog is the text of CHANGELOG.md, whose newest release the help
	// window shows. It is not read from the environment: main sets it from the
	// copy built into the binary.
	Changelog string
	// Changelogs are the changelog in the other languages of the interface, by
	// the language's code (docs/changelog/<code>.md, ADR 0141); a release one
	// lacks is shown in English. main sets them too.
	Changelogs map[string]string
	// APIDocs is the text of docs/api.md, served at GET /api/docs (empty: not served).
	APIDocs string
	// APISchema is docs/api.schema.json, served at GET /api/schema (nil: not served).
	APISchema []byte

	// RTCStun lists the STUN servers voice chat uses to find a path between
	// players (BINGLE_RTC_STUN, comma separated "stun:host:port" URLs). The
	// default is Google's public one; "none" means no STUN server.
	RTCStun []string
	// RTCTurnURLs and RTCTurnSecret describe a TURN relay (coturn) for players
	// whose network blocks direct connections (BINGLE_RTC_TURN_URLS, comma
	// separated "turn:host:port" / "turns:host:port" URLs, and
	// BINGLE_RTC_TURN_SECRET, coturn's static-auth-secret). Bingle then hands
	// each player time-limited credentials for it. Unset: no relay.
	RTCTurnURLs   []string
	RTCTurnSecret string
}

// Load reads configuration from environment variables, falling back to
// defaults when unset. The steps run in this order, and the first to find
// something wrong is the error reported.
func Load() (Config, error) {
	cfg := Config{
		Addr:        defaultAddr,
		DBPath:      defaultDBPath,
		LogFormat:   defaultLogFormat,
		MetricsAddr: defaultMetricsAddr,
		SlowRequest: defaultSlowRequest,

		MetricsSample:     defaultMetricsSample,
		MetricsRetainDays: defaultMetricsRetainDays,
		ClientErrors:      true,
	}
	for _, step := range []func(*Config) error{
		loadLogging,
		loadListener,
		loadTLSEmail,
		loadTLSDomains,
		loadTransport,
		loadMail,
		loadTranslate,
		loadBotLadder,
		loadBatchLimits,
		loadLiveCPUs,
		loadRTC,
		loadHSTS,
		loadPublicURL,
		loadMetrics,
		loadMetricsDB,
		loadSignup,
		loadSessions,
		loadAuthMode,
		loadPacks,
		loadAdmin,
		loadGuestIdle,
		loadJournal,
		loadMetricsHistory,
		loadDebug,
		loadBrand,
		loadRetention,
	} {
		if err := step(&cfg); err != nil {
			return Config{}, err
		}
	}
	return cfg, nil
}

// loadLogging reads how much the server says and in what format.
func loadLogging(cfg *Config) error {
	// slog.Level parses "debug", "info", "warn" and "error" itself, in any
	// case, and its zero value is already info.
	if v := strings.TrimSpace(os.Getenv("BINGLE_LOG_LEVEL")); v != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(v)); err != nil {
			return fmt.Errorf("config: BINGLE_LOG_LEVEL must be debug, info, warn or error, got %q", v)
		}
	}
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("BINGLE_LOG_FORMAT"))); v != "" {
		if v != "text" && v != "json" {
			return fmt.Errorf("config: BINGLE_LOG_FORMAT must be text or json, got %q", v)
		}
		cfg.LogFormat = v
	}
	return nil
}

// loadPacks reads the capabilities file and the folders of packs and client
// builds. They are paths only: nothing is read from them here.
func loadPacks(cfg *Config) error {
	cfg.CapsFile = "bingle-capabilities.yaml"
	if v, ok := os.LookupEnv("BINGLE_CAPS_FILE"); ok {
		cfg.CapsFile = strings.TrimSpace(v)
	}
	cfg.Packs = strings.TrimSpace(os.Getenv("BINGLE_PACKS"))
	cfg.ClientBuilds = strings.TrimSpace(os.Getenv("BINGLE_CLIENT_BUILDS"))
	return nil
}

// parseBool reads an on/off setting, refusing anything ambiguous.
func parseBool(name, raw string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "0", "off", "false", "no":
		return false, nil
	case "1", "on", "true", "yes":
		return true, nil
	default:
		return false, fmt.Errorf("config: %s must be on or off (1/0, on/off, true/false), got %q", name, raw)
	}
}

// parseDays is time.ParseDuration with days as well: "90d", or "36h".
func parseDays(v string) (time.Duration, error) {
	if n, ok := strings.CutSuffix(v, "d"); ok {
		days, err := strconv.Atoi(n)
		if err != nil || days < 0 {
			return 0, fmt.Errorf("not a number of days: %q", v)
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}
	return time.ParseDuration(v)
}
