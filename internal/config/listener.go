package config

import (
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Connection is how game sockets are watched (see session.ConnectionTimes).
type Connection struct {
	PingEvery   time.Duration
	PingTimeout time.Duration
	Grace       time.Duration
}

// TLSEnabled reports whether bingle serves HTTPS, by automatic certificates,
// by a certificate and key from files, or by one it generates for itself.
func (c Config) TLSEnabled() bool {
	return len(c.TLSDomains) > 0 || (c.TLSCert != "" && c.TLSKey != "") || c.TLSSelfSigned
}

// LoopbackBind reports whether the public listener is reachable only from this
// machine. It is what makes `./bin/bingle` with nothing configured, and every
// in-process test, legal under the secure-connection rule.
func (c Config) LoopbackBind() bool {
	local, err := LoopbackAddr(c.Addr)
	return err == nil && local
}

// SecureConnection reports whether a client's connection to bingle will be
// secure: bingle terminates TLS, or a trusted proxy does.
func (c Config) SecureConnection() bool {
	return c.TLSEnabled() || c.TrustProxy
}

// loadListener reads the address, the database and the certificate files.
func loadListener(cfg *Config) error {
	if v := os.Getenv("BINGLE_ADDR"); v != "" {
		cfg.Addr = v
	}
	if v := os.Getenv("BINGLE_DB_PATH"); v != "" {
		cfg.DBPath = v
	}
	if v := os.Getenv("BINGLE_TLS_CERT"); v != "" {
		cfg.TLSCert = v
	}
	if v := os.Getenv("BINGLE_TLS_KEY"); v != "" {
		cfg.TLSKey = v
	}
	return nil
}

// loadTLSEmail reads the contact address for automatic certificates.
func loadTLSEmail(cfg *Config) error {
	if e := strings.TrimSpace(os.Getenv("BINGLE_TLS_EMAIL")); e != "" {
		a, err := mail.ParseAddress(e)
		if err != nil {
			return fmt.Errorf("config: BINGLE_TLS_EMAIL: %q is not an email address", e)
		}
		cfg.TLSEmail = a.Address
	}
	return nil
}

// loadTLSDomains reads the names to get automatic certificates for, and what
// that changes: the default port, the plain HTTP listener and the cache.
func loadTLSDomains(cfg *Config) error {
	addrSet := os.Getenv("BINGLE_ADDR") != ""
	v := os.Getenv("BINGLE_TLS_DOMAIN")
	if strings.TrimSpace(v) == "" {
		return nil
	}
	domains, err := ParseTLSDomains(v)
	if err != nil {
		return fmt.Errorf("config: BINGLE_TLS_DOMAIN: %w", err)
	}
	if cfg.TLSCert != "" || cfg.TLSKey != "" {
		return fmt.Errorf("config: BINGLE_TLS_DOMAIN (automatic certificates) and BINGLE_TLS_CERT/BINGLE_TLS_KEY (certificate files) cannot both be set")
	}
	cfg.TLSDomains = domains
	if !addrSet {
		cfg.Addr = defaultTLSAddr
	}
	cfg.HTTPAddr = defaultHTTPAddr
	if a := os.Getenv("BINGLE_HTTP_ADDR"); a != "" {
		cfg.HTTPAddr = a
	}
	if cfg.HTTPAddr == cfg.Addr {
		return fmt.Errorf("config: BINGLE_HTTP_ADDR and BINGLE_ADDR are both %q", cfg.Addr)
	}
	cfg.TLSCacheDir = defaultCacheDir(cfg.DBPath)
	if c := strings.TrimSpace(os.Getenv("BINGLE_TLS_CACHE")); c != "" {
		cfg.TLSCacheDir = c
	}
	if u := strings.TrimSpace(os.Getenv("BINGLE_TLS_ACME_URL")); u != "" {
		if _, err := ParsePublicURL(u); err != nil {
			return fmt.Errorf("config: BINGLE_TLS_ACME_URL: %w", err)
		}
		cfg.ACMEURL = u
	}
	return nil
}

// loadHSTS reads how long browsers are told to insist on HTTPS.
func loadHSTS(cfg *Config) error {
	if v := os.Getenv("BINGLE_TLS_HSTS_SECONDS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return fmt.Errorf("config: BINGLE_TLS_HSTS_SECONDS must be a non-negative integer, got %q", v)
		}
		cfg.HSTSSeconds = n
	}
	return nil
}

// loadPublicURL reads the address people are sent to, which invite links
// and sign-in providers use.
func loadPublicURL(cfg *Config) error {
	if v := strings.TrimSpace(os.Getenv("BINGLE_PUBLIC_URL")); v != "" {
		u, err := ParsePublicURL(v)
		if err != nil {
			return fmt.Errorf("config: BINGLE_PUBLIC_URL: %w", err)
		}
		cfg.PublicURL = u
	}

	// Invite links point at the HTTPS name unless told otherwise.
	if cfg.PublicURL == "" && len(cfg.TLSDomains) > 0 {
		cfg.PublicURL = "https://" + cfg.TLSDomains[0]
	}
	return nil
}

// LoopbackAddr reports whether a listen address is reachable only from this
// machine. A bare port (":9095") or an unspecified host ("0.0.0.0:9095") is
// not: both accept from anywhere.
func LoopbackAddr(addr string) (bool, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return false, fmt.Errorf("%q must be host:port, such as 127.0.0.1:9095: %w", addr, err)
	}
	if port == "" {
		return false, fmt.Errorf("%q has no port", addr)
	}
	if host == "" {
		return false, nil // ":9095" listens on every interface
	}
	ip := net.ParseIP(host)
	if ip == nil {
		// A name: "localhost" is the only one worth treating as loopback
		// without resolving it, and resolution belongs nowhere near config.
		return strings.EqualFold(host, "localhost"), nil
	}
	return ip.IsLoopback(), nil
}

// ParsePublicURL checks a public base URL and returns it without a trailing
// slash: an absolute http or https URL with a host, and no query or fragment.
func ParsePublicURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("%q is not a URL: %w", raw, err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("%q must be an absolute http or https URL such as https://games.example.com", raw)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("%q must not have a query or a fragment", raw)
	}
	return strings.TrimRight(u.String(), "/"), nil
}

var hostLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

// ParseTLSDomains reads a comma separated list of host names to get
// certificates for: plain DNS names (lower-cased), with no scheme, port, path
// or wildcard, and not IP addresses — a public certificate authority issues
// for names it can reach, one by one.
func ParseTLSDomains(raw string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		d := strings.ToLower(strings.TrimSpace(part))
		if d == "" {
			continue
		}
		if strings.ContainsAny(d, "/:*@ ") {
			return nil, fmt.Errorf("%q must be a bare host name such as games.example.com (no scheme, port or wildcard)", d)
		}
		d = strings.TrimSuffix(d, ".")
		labels := strings.Split(d, ".")
		if net.ParseIP(d) != nil || len(labels) < 2 || len(d) > 253 {
			return nil, fmt.Errorf("%q must be a public DNS name such as games.example.com (not an IP address or a single label)", d)
		}
		for _, l := range labels {
			if len(l) > 63 || !hostLabel.MatchString(l) {
				return nil, fmt.Errorf("%q is not a valid host name", d)
			}
		}
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no host name given")
	}
	return out, nil
}

// loadTransport reads the settings that decide how a client reaches bingle,
// and enforces the rule the whole of docs/history/auth-and-accounts-plan.md
// rests on: **the connection must be secure**.
//
// Secure means TLS at bingle — certificate files, ACME, or one it generates —
// or plain HTTP behind a proxy that terminates TLS and says so. The one
// exemption is a bind only this machine can reach, which is what keeps
// `./bin/bingle` on a laptop and every in-process test working with nothing
// configured.
//
// It is enforced here, at startup, rather than at the first request: a server
// that would hand out passwords over plain HTTP should not come up at all.
func loadTransport(cfg *Config) error {
	on, err := parseBool("BINGLE_TLS_SELFSIGNED", os.Getenv("BINGLE_TLS_SELFSIGNED"))
	if err != nil {
		return err
	}
	cfg.TLSSelfSigned = on
	if cfg.TLSSelfSigned && len(cfg.TLSDomains) > 0 {
		return fmt.Errorf("config: BINGLE_TLS_SELFSIGNED and BINGLE_TLS_DOMAIN (automatic certificates) cannot both be set: pick which certificate to serve")
	}
	if cfg.TLSSelfSigned && (cfg.TLSCert != "" || cfg.TLSKey != "") {
		return fmt.Errorf("config: BINGLE_TLS_SELFSIGNED and BINGLE_TLS_CERT/BINGLE_TLS_KEY cannot both be set: pick which certificate to serve")
	}
	// A generated certificate needs somewhere to live across restarts.
	if cfg.TLSSelfSigned && cfg.TLSCacheDir == "" {
		cfg.TLSCacheDir = defaultCacheDir(cfg.DBPath)
		if c := strings.TrimSpace(os.Getenv("BINGLE_TLS_CACHE")); c != "" {
			cfg.TLSCacheDir = c
		}
	}

	if on, err = parseBool("BINGLE_TRUST_PROXY", os.Getenv("BINGLE_TRUST_PROXY")); err != nil {
		return err
	}
	cfg.TrustProxy = on
	// BINGLE_TRUST_PROXY together with TLS is allowed, and deliberately not
	// refused. It is unusual — a proxy forwarding to bingle over TLS — but it
	// is not wrong: a request that arrives over TLS is secure whatever the
	// headers say, and the forwarded scheme is only consulted when it does
	// not. Refusing the combination would make the container image, which
	// generates a certificate for itself, impossible to put behind a proxy
	// without first knowing to unset that.

	if on, err = parseBool("BINGLE_DEV", os.Getenv("BINGLE_DEV")); err != nil {
		return err
	}
	cfg.Dev = on
	if cfg.Dev && !cfg.LoopbackBind() {
		return fmt.Errorf("config: BINGLE_DEV is on and bingle is listening on %q, which is not loopback. BINGLE_DEV turns on deterministic development credentials; on anything a network can reach, that is a published administrator account", cfg.Addr)
	}
	if cfg.Dev && cfg.TrustProxy {
		return fmt.Errorf("config: BINGLE_DEV and BINGLE_TRUST_PROXY cannot both be set: behind a proxy every request looks local, so the loopback exemptions BINGLE_DEV relies on do not hold")
	}

	if !cfg.SecureConnection() && !cfg.LoopbackBind() {
		return fmt.Errorf("config: bingle is listening on %q, which a network can reach, with no secure connection. "+
			"Set BINGLE_TLS_DOMAIN for automatic certificates, BINGLE_TLS_CERT and BINGLE_TLS_KEY for your own, "+
			"BINGLE_TLS_SELFSIGNED=1 for a generated one, or BINGLE_TRUST_PROXY=1 if a proxy in front of bingle terminates TLS. "+
			"A loopback address such as 127.0.0.1:8080 needs none of these", cfg.Addr)
	}
	return nil
}

// defaultCacheDir is where certificates are kept: beside the database, so a
// backup of that directory takes them.
func defaultCacheDir(dbPath string) string {
	return filepath.Join(filepath.Dir(dbPath), "certs")
}
