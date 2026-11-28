package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Mail is the outgoing mail setup for email notifications. The feature is on
// only when Host, Password and From are all set (Enabled).
type Mail struct {
	// Host and Port are the SMTP server (BINGLE_SMTP_HOST, BINGLE_SMTP_PORT,
	// default 587).
	Host string
	Port int
	// User is the login name (BINGLE_SMTP_USER; defaults to From).
	User string
	// Password is read from the file BINGLE_SMTP_PASSWORD_FILE, which must not
	// be readable by group or others. There is deliberately no plain
	// environment variable for it.
	Password Secret
	// From is the sender address: BINGLE_TLS_EMAIL.
	From string
	// Mode is "starttls" (the default: port 587 style) or "tls" (implicit TLS,
	// port 465 style) (BINGLE_SMTP_TLS). Mail is never sent in the clear.
	Mode string
	// CAFile is a PEM file with the certificate that signs the server's
	// (BINGLE_SMTP_CA_FILE), for a server with a certificate of its own such as
	// Proton Mail Bridge on this machine. Empty means the system's roots.
	CAFile string
	// HourlyLimit and DailyLimit cap all mail bingle sends (BINGLE_MAIL_HOURLY_LIMIT,
	// BINGLE_MAIL_DAILY_LIMIT; 20 and 150).
	HourlyLimit int
	DailyLimit  int
	// AwayUnit is the length of a "minute" in the away setting; zero means a
	// real minute (tests shorten it).
	AwayUnit time.Duration
}

// Enabled reports whether email notifications are set up.
func (m Mail) Enabled() bool { return m.Host != "" && m.Password.Set() && m.From != "" }

// Translate is the translation service on the server's own machine or
// network that chat is translated by (ADR 0143). It is on only when URL is set.
type Translate struct {
	// URL is the service's base, such as "http://127.0.0.1:11434/v1" for
	// Ollama (BINGLE_TRANSLATE_URL). Empty turns translation off.
	URL string
	// Model is the model the service is asked for (BINGLE_TRANSLATE_MODEL);
	// required with URL.
	Model string
	// API is how the service is spoken to (BINGLE_TRANSLATE_API): "openai",
	// the /chat/completions endpoint Ollama, llama.cpp and vLLM serve.
	API string
	// Workers is how many requests are made at once (BINGLE_TRANSLATE_WORKERS,
	// default 1).
	Workers int
	// Timeout bounds one request (BINGLE_TRANSLATE_TIMEOUT, default 20s).
	Timeout time.Duration
}

// Enabled reports whether a translation service is set up.
func (t Translate) Enabled() bool { return t.URL != "" }

// DefaultRTCStun is the STUN server used when BINGLE_RTC_STUN is not set.
const DefaultRTCStun = "stun:stun.l.google.com:19302"

// loadRTC reads the STUN and TURN servers voice calls are offered.
func loadRTC(cfg *Config) error {
	stun, err := parseICEList("BINGLE_RTC_STUN", os.Getenv("BINGLE_RTC_STUN"), []string{"stun:", "stuns:"})
	if err != nil {
		return err
	}
	if len(stun) == 0 && strings.TrimSpace(os.Getenv("BINGLE_RTC_STUN")) == "" {
		stun = []string{DefaultRTCStun}
	}
	cfg.RTCStun = stun
	turn, err := parseICEList("BINGLE_RTC_TURN_URLS", os.Getenv("BINGLE_RTC_TURN_URLS"), []string{"turn:", "turns:"})
	if err != nil {
		return err
	}
	cfg.RTCTurnURLs = turn
	cfg.RTCTurnSecret = os.Getenv("BINGLE_RTC_TURN_SECRET")
	if len(turn) > 0 && cfg.RTCTurnSecret == "" {
		return fmt.Errorf("config: BINGLE_RTC_TURN_URLS needs BINGLE_RTC_TURN_SECRET (coturn's static-auth-secret)")
	}
	if len(turn) == 0 && cfg.RTCTurnSecret != "" {
		return fmt.Errorf("config: BINGLE_RTC_TURN_SECRET needs BINGLE_RTC_TURN_URLS")
	}
	return nil
}

// parseICEList reads a comma separated list of STUN or TURN URLs, each starting
// with one of the schemes. "none" (alone) gives an empty list.
func parseICEList(name, raw string, schemes []string) ([]string, error) {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		u := strings.TrimSpace(part)
		if u == "" || strings.EqualFold(u, "none") {
			continue
		}
		ok := false
		for _, sc := range schemes {
			if strings.HasPrefix(strings.ToLower(u), sc) && len(u) > len(sc) {
				ok = true
			}
		}
		if !ok || strings.ContainsAny(u, " \t") {
			return nil, fmt.Errorf("config: %s: %q must be a URL starting with %s", name, u, strings.Join(schemes, " or "))
		}
		out = append(out, u)
	}
	return out, nil
}

// loadMail reads the BINGLE_SMTP_* and BINGLE_MAIL_* settings. Without
// BINGLE_SMTP_HOST the feature is simply off.
func loadMail(cfg *Config) error {
	m := Mail{Port: 587, Mode: "starttls", HourlyLimit: 20, DailyLimit: 150, From: cfg.TLSEmail}
	m.Host = strings.TrimSpace(os.Getenv("BINGLE_SMTP_HOST"))
	if m.Host == "" {
		if os.Getenv("BINGLE_SMTP_PASSWORD_FILE") != "" {
			return fmt.Errorf("config: BINGLE_SMTP_PASSWORD_FILE needs BINGLE_SMTP_HOST")
		}
		return nil
	}
	if strings.ContainsAny(m.Host, "/ :@") {
		return fmt.Errorf("config: BINGLE_SMTP_HOST: %q must be a bare host name", m.Host)
	}
	if v := os.Getenv("BINGLE_SMTP_PORT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("config: BINGLE_SMTP_PORT must be a port number, got %q", v)
		}
		m.Port = n
	}
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("BINGLE_SMTP_TLS"))); v != "" {
		if v != "starttls" && v != "tls" {
			return fmt.Errorf("config: BINGLE_SMTP_TLS must be starttls or tls, got %q", v)
		}
		m.Mode = v
	}
	m.User = strings.TrimSpace(os.Getenv("BINGLE_SMTP_USER"))
	if m.User == "" {
		m.User = m.From
	}
	m.CAFile = strings.TrimSpace(os.Getenv("BINGLE_SMTP_CA_FILE"))
	for name, dst := range map[string]*int{"BINGLE_MAIL_HOURLY_LIMIT": &m.HourlyLimit, "BINGLE_MAIL_DAILY_LIMIT": &m.DailyLimit} {
		if v := os.Getenv(name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				return fmt.Errorf("config: %s must be a positive integer, got %q", name, v)
			}
			*dst = n
		}
	}
	if m.From == "" {
		return fmt.Errorf("config: BINGLE_SMTP_HOST needs BINGLE_TLS_EMAIL, the address the mail is sent from")
	}
	file := os.Getenv("BINGLE_SMTP_PASSWORD_FILE")
	if file == "" {
		return fmt.Errorf("config: BINGLE_SMTP_HOST needs BINGLE_SMTP_PASSWORD_FILE (the password is never read from the environment)")
	}
	pw, err := readSecretFile(file)
	if err != nil {
		return fmt.Errorf("config: BINGLE_SMTP_PASSWORD_FILE: %w", err)
	}
	m.Password = NewSecret(pw)
	cfg.Mail = m
	return nil
}

// loadTranslate reads the BINGLE_TRANSLATE_* settings. Without
// BINGLE_TRANSLATE_URL translation is simply off.
func loadTranslate(cfg *Config) error {
	t := Translate{API: "openai", Workers: 1, Timeout: 20 * time.Second}
	raw := strings.TrimSpace(os.Getenv("BINGLE_TRANSLATE_URL"))
	if raw == "" {
		for _, name := range []string{"BINGLE_TRANSLATE_MODEL", "BINGLE_TRANSLATE_API", "BINGLE_TRANSLATE_WORKERS", "BINGLE_TRANSLATE_TIMEOUT"} {
			if os.Getenv(name) != "" {
				return fmt.Errorf("config: %s needs BINGLE_TRANSLATE_URL", name)
			}
		}
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("config: BINGLE_TRANSLATE_URL must be an http or https URL with a host and no login, query or fragment, got %q", raw)
	}
	t.URL = strings.TrimRight(raw, "/")
	t.Model = strings.TrimSpace(os.Getenv("BINGLE_TRANSLATE_MODEL"))
	if t.Model == "" {
		return fmt.Errorf("config: BINGLE_TRANSLATE_URL needs BINGLE_TRANSLATE_MODEL, the model to ask for")
	}
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("BINGLE_TRANSLATE_API"))); v != "" {
		if v != "openai" {
			return fmt.Errorf("config: BINGLE_TRANSLATE_API must be openai, got %q", v)
		}
		t.API = v
	}
	if v := os.Getenv("BINGLE_TRANSLATE_WORKERS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 32 {
			return fmt.Errorf("config: BINGLE_TRANSLATE_WORKERS must be a whole number from 1 to 32, got %q", v)
		}
		t.Workers = n
	}
	if v := os.Getenv("BINGLE_TRANSLATE_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < time.Second || d > 5*time.Minute {
			return fmt.Errorf("config: BINGLE_TRANSLATE_TIMEOUT must be a duration from 1s to 5m, got %q", v)
		}
		t.Timeout = d
	}
	cfg.Translate = t
	return nil
}
