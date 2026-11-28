package config

import (
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

// loadSignup reads who may make an account.
func loadSignup(cfg *Config) error {
	cfg.Signup = "open"
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("BINGLE_SIGNUP"))); v != "" {
		if v != "open" && v != "invite" && v != "closed" {
			return fmt.Errorf("config: BINGLE_SIGNUP must be open, invite or closed, got %q", v)
		}
		cfg.Signup = v
	}
	return nil
}

// loadSessions reads how long a sign-in lasts.
func loadSessions(cfg *Config) error {
	cfg.SessionIdle, cfg.SessionMax = 14*24*time.Hour, 90*24*time.Hour
	for _, d := range []struct {
		name string
		to   *time.Duration
	}{{"BINGLE_SESSION_IDLE", &cfg.SessionIdle}, {"BINGLE_SESSION_MAX", &cfg.SessionMax}} {
		if v := strings.TrimSpace(os.Getenv(d.name)); v != "" {
			got, err := parseDays(v)
			if err != nil || got < time.Hour {
				return fmt.Errorf("config: %s must be a duration of an hour or more, such as 14d or 36h, got %q", d.name, v)
			}
			*d.to = got
		}
	}
	if cfg.SessionIdle > cfg.SessionMax {
		return fmt.Errorf("config: BINGLE_SESSION_IDLE (%s) is longer than BINGLE_SESSION_MAX (%s)", cfg.SessionIdle, cfg.SessionMax)
	}
	return nil
}

// loadAuthMode reads whether guests may play.
func loadAuthMode(cfg *Config) error {
	cfg.AuthMode = "hybrid"
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("BINGLE_AUTH_MODE"))); v != "" {
		if v != "hybrid" && v != "closed" {
			return fmt.Errorf("config: BINGLE_AUTH_MODE must be hybrid or closed, got %q", v)
		}
		cfg.AuthMode = v
	}
	return nil
}

// loadAdmin reads the first administrator and the sign-in providers.
func loadAdmin(cfg *Config) error {
	cfg.AdminHandle = "admin"
	if v := strings.TrimSpace(os.Getenv("BINGLE_ADMIN_HANDLE")); v != "" {
		cfg.AdminHandle = v
	}
	cfg.AdminEmail = strings.TrimSpace(os.Getenv("BINGLE_ADMIN_EMAIL"))
	cfg.AdminPassword = NewSecret(os.Getenv("BINGLE_ADMIN_PASSWORD"))
	oidc, err := loadOIDC(cfg.PublicURL)
	if err != nil {
		return err
	}
	cfg.OIDC = oidc
	return nil
}

// loadGuestIdle reads how long an idle guest is kept.
func loadGuestIdle(cfg *Config) error {
	cfg.GuestIdle = defaultGuestIdle
	if v := strings.TrimSpace(os.Getenv("BINGLE_GUEST_IDLE")); v != "" {
		d, err := parseDays(v)
		if err != nil || d < time.Hour {
			return fmt.Errorf("config: BINGLE_GUEST_IDLE must be a duration of an hour or more, such as 90d or 720h, got %q", v)
		}
		cfg.GuestIdle = d
	}
	return nil
}

// SeedPasswordDeterministic reports whether the first administrator may get
// the well-known development password: under BINGLE_DEV, or on a loopback
// bind — and never behind a trusted proxy, where every request looks local.
func (c Config) SeedPasswordDeterministic() bool {
	return !c.TrustProxy && (c.Dev || c.LoopbackBind())
}

// SeedAdminEmail is the first administrator's address: BINGLE_ADMIN_EMAIL, or
// the handle at the public URL's host, or at localhost.
func (c Config) SeedAdminEmail() string {
	if c.AdminEmail != "" {
		return c.AdminEmail
	}
	handle := c.AdminHandle
	if handle == "" {
		handle = "admin"
	}
	host := "localhost.localdomain"
	if u, err := url.Parse(c.PublicURL); err == nil && u.Hostname() != "" && strings.Contains(u.Hostname(), ".") {
		host = u.Hostname()
	}
	return handle + "@" + host
}

// OIDCProvider is one OpenID Connect provider people may sign in with.
type OIDCProvider struct {
	// ID is the provider's name in the URLs (/auth/oidc/<id>/…) and in the
	// variables' names, lower case.
	ID string
	// Issuer is the provider's issuer URL, whose discovery document says
	// the rest.
	Issuer       string
	ClientID     string
	ClientSecret Secret
	// Scopes are asked for; "openid email profile" by default.
	Scopes []string
	// Label is the button's: "Sign in with <Label>".
	Label string
}

var oidcIDRe = regexp.MustCompile(`^[a-z][a-z0-9]{0,23}$`)

// loadOIDC reads BINGLE_OIDC_PROVIDERS ("google,corp") and, for each,
// BINGLE_OIDC_<ID>_ISSUER, _CLIENT_ID, _CLIENT_SECRET (or
// _CLIENT_SECRET_FILE), _SCOPES and _LABEL. A provider needs a public URL:
// it sends people back to it.
func loadOIDC(publicURL string) ([]OIDCProvider, error) {
	list := strings.TrimSpace(os.Getenv("BINGLE_OIDC_PROVIDERS"))
	if list == "" {
		return nil, nil
	}
	if publicURL == "" {
		return nil, fmt.Errorf("config: BINGLE_OIDC_PROVIDERS needs BINGLE_PUBLIC_URL: a provider sends people back to it, at /auth/oidc/<id>/callback")
	}
	var out []OIDCProvider
	seen := map[string]bool{}
	for _, raw := range strings.Split(list, ",") {
		id := strings.ToLower(strings.TrimSpace(raw))
		if id == "" {
			continue
		}
		if !oidcIDRe.MatchString(id) || seen[id] {
			return nil, fmt.Errorf("config: BINGLE_OIDC_PROVIDERS: %q is not a provider name (a–z and digits, a letter first) or is there twice", raw)
		}
		seen[id] = true
		env := "BINGLE_OIDC_" + strings.ToUpper(id) + "_"
		p := OIDCProvider{ID: id, Issuer: strings.TrimSpace(os.Getenv(env + "ISSUER")), ClientID: strings.TrimSpace(os.Getenv(env + "CLIENT_ID")),
			Label: strings.TrimSpace(os.Getenv(env + "LABEL")), Scopes: strings.Fields(os.Getenv(env + "SCOPES"))}
		secret := os.Getenv(env + "CLIENT_SECRET")
		if file := os.Getenv(env + "CLIENT_SECRET_FILE"); file != "" {
			if secret != "" {
				return nil, fmt.Errorf("config: set %sCLIENT_SECRET or %sCLIENT_SECRET_FILE, not both", env, env)
			}
			s, err := readSecretFile(file)
			if err != nil {
				return nil, fmt.Errorf("config: %sCLIENT_SECRET_FILE: %w", env, err)
			}
			secret = s
		}
		p.ClientSecret = NewSecret(secret)
		if u, err := url.Parse(p.Issuer); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return nil, fmt.Errorf("config: %sISSUER must be the provider's issuer URL, got %q", env, p.Issuer)
		}
		if p.ClientID == "" || !p.ClientSecret.Set() {
			return nil, fmt.Errorf("config: %sCLIENT_ID and %sCLIENT_SECRET are needed", env, env)
		}
		if len(p.Scopes) == 0 {
			p.Scopes = []string{"openid", "email", "profile"}
		}
		if p.Label == "" {
			p.Label = strings.ToUpper(id[:1]) + id[1:]
		}
		out = append(out, p)
	}
	return out, nil
}
