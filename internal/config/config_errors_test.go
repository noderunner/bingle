package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// unsetBingleEnv removes every BINGLE_ variable for the test and restores it
// afterwards, so a case sees exactly the variables it sets.
func unsetBingleEnv(t *testing.T) {
	t.Helper()
	for _, kv := range os.Environ() {
		name, val, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, "BINGLE_") {
			t.Setenv(name, val)
			_ = os.Unsetenv(name)
		}
	}
}

func secretFile(t *testing.T, content string, mode os.FileMode) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	return p
}

type env map[string]string

// TestLoad_ErrorsWordForWord pins the message of every refusal Load makes
// for one thing wrong at a time, and which of two wrong things is reported
// first.
func TestLoad_ErrorsWordForWord(t *testing.T) {
	good := secretFile(t, "hunter2\n", 0o600)
	loose := secretFile(t, "hunter2\n", 0o644)
	empty := secretFile(t, "\n", 0o600)
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing")
	smtp := env{"BINGLE_SMTP_HOST": "mail.example.com", "BINGLE_TLS_EMAIL": "ops@example.com", "BINGLE_SMTP_PASSWORD_FILE": good}
	tr := env{"BINGLE_TRANSLATE_URL": "http://127.0.0.1:11434", "BINGLE_TRANSLATE_MODEL": "m"}
	oidc := func(extra env) env {
		e := env{"BINGLE_PUBLIC_URL": "https://games.example.com", "BINGLE_OIDC_PROVIDERS": "corp",
			"BINGLE_OIDC_CORP_ISSUER": "https://id.example.com", "BINGLE_OIDC_CORP_CLIENT_ID": "id", "BINGLE_OIDC_CORP_CLIENT_SECRET": "s"}
		for k, v := range extra {
			e[k] = v
		}
		return e
	}
	merge := func(ms ...env) env {
		out := env{}
		for _, m := range ms {
			for k, v := range m {
				out[k] = v
			}
		}
		return out
	}
	const badDomainDev = `config: BINGLE_DEV is on and bingle is listening on ":8080", which is not loopback. BINGLE_DEV turns on deterministic development credentials; on anything a network can reach, that is a published administrator account`
	for _, c := range []struct {
		name string
		env  env
		want string
	}{
		{"log level", env{"BINGLE_LOG_LEVEL": "loud"}, `config: BINGLE_LOG_LEVEL must be debug, info, warn or error, got "loud"`},
		{"log format", env{"BINGLE_LOG_FORMAT": "xml"}, `config: BINGLE_LOG_FORMAT must be text or json, got "xml"`},
		{"tls email", env{"BINGLE_TLS_EMAIL": "nobody"}, `config: BINGLE_TLS_EMAIL: "nobody" is not an email address`},
		{"tls domain", env{"BINGLE_TLS_DOMAIN": "https://x.example.com"}, `config: BINGLE_TLS_DOMAIN: "https://x.example.com" must be a bare host name such as games.example.com (no scheme, port or wildcard)`},
		{"tls domain empty list", env{"BINGLE_TLS_DOMAIN": ","}, `config: BINGLE_TLS_DOMAIN: no host name given`},
		{"tls domain and cert", env{"BINGLE_TLS_DOMAIN": "a.example.com", "BINGLE_TLS_CERT": "c.pem"}, `config: BINGLE_TLS_DOMAIN (automatic certificates) and BINGLE_TLS_CERT/BINGLE_TLS_KEY (certificate files) cannot both be set`},
		{"http addr is addr", env{"BINGLE_TLS_DOMAIN": "a.example.com", "BINGLE_ADDR": ":80"}, `config: BINGLE_HTTP_ADDR and BINGLE_ADDR are both ":80"`},
		{"acme url", env{"BINGLE_TLS_DOMAIN": "a.example.com", "BINGLE_TLS_ACME_URL": "nope"}, `config: BINGLE_TLS_ACME_URL: "nope" must be an absolute http or https URL such as https://games.example.com`},
		{"selfsigned not a bool", env{"BINGLE_TLS_SELFSIGNED": "maybe"}, `config: BINGLE_TLS_SELFSIGNED must be on or off (1/0, on/off, true/false), got "maybe"`},
		{"selfsigned and domain", env{"BINGLE_TLS_SELFSIGNED": "1", "BINGLE_TLS_DOMAIN": "a.example.com"}, `config: BINGLE_TLS_SELFSIGNED and BINGLE_TLS_DOMAIN (automatic certificates) cannot both be set: pick which certificate to serve`},
		{"selfsigned and cert", env{"BINGLE_TLS_SELFSIGNED": "1", "BINGLE_TLS_KEY": "k.pem"}, `config: BINGLE_TLS_SELFSIGNED and BINGLE_TLS_CERT/BINGLE_TLS_KEY cannot both be set: pick which certificate to serve`},
		{"trust proxy not a bool", env{"BINGLE_TRUST_PROXY": "maybe"}, `config: BINGLE_TRUST_PROXY must be on or off (1/0, on/off, true/false), got "maybe"`},
		{"dev not a bool", env{"BINGLE_DEV": "maybe"}, `config: BINGLE_DEV must be on or off (1/0, on/off, true/false), got "maybe"`},
		{"dev off loopback", env{"BINGLE_DEV": "1", "BINGLE_ADDR": ":8080"}, badDomainDev},
		{"dev behind proxy", env{"BINGLE_DEV": "1", "BINGLE_TRUST_PROXY": "1"}, `config: BINGLE_DEV and BINGLE_TRUST_PROXY cannot both be set: behind a proxy every request looks local, so the loopback exemptions BINGLE_DEV relies on do not hold`},
		{"insecure bind", env{"BINGLE_ADDR": ":8080"}, `config: bingle is listening on ":8080", which a network can reach, with no secure connection. ` +
			`Set BINGLE_TLS_DOMAIN for automatic certificates, BINGLE_TLS_CERT and BINGLE_TLS_KEY for your own, ` +
			`BINGLE_TLS_SELFSIGNED=1 for a generated one, or BINGLE_TRUST_PROXY=1 if a proxy in front of bingle terminates TLS. ` +
			`A loopback address such as 127.0.0.1:8080 needs none of these`},

		{"smtp file without host", env{"BINGLE_SMTP_PASSWORD_FILE": good}, `config: BINGLE_SMTP_PASSWORD_FILE needs BINGLE_SMTP_HOST`},
		{"smtp host", merge(smtp, env{"BINGLE_SMTP_HOST": "a/b"}), `config: BINGLE_SMTP_HOST: "a/b" must be a bare host name`},
		{"smtp port", merge(smtp, env{"BINGLE_SMTP_PORT": "0"}), `config: BINGLE_SMTP_PORT must be a port number, got "0"`},
		{"smtp tls", merge(smtp, env{"BINGLE_SMTP_TLS": "ssl"}), `config: BINGLE_SMTP_TLS must be starttls or tls, got "ssl"`},
		{"mail hourly", merge(smtp, env{"BINGLE_MAIL_HOURLY_LIMIT": "0"}), `config: BINGLE_MAIL_HOURLY_LIMIT must be a positive integer, got "0"`},
		{"mail daily", merge(smtp, env{"BINGLE_MAIL_DAILY_LIMIT": "x"}), `config: BINGLE_MAIL_DAILY_LIMIT must be a positive integer, got "x"`},
		{"smtp without sender", env{"BINGLE_SMTP_HOST": "mail.example.com", "BINGLE_SMTP_PASSWORD_FILE": good}, `config: BINGLE_SMTP_HOST needs BINGLE_TLS_EMAIL, the address the mail is sent from`},
		{"smtp without password file", env{"BINGLE_SMTP_HOST": "mail.example.com", "BINGLE_TLS_EMAIL": "ops@example.com"}, `config: BINGLE_SMTP_HOST needs BINGLE_SMTP_PASSWORD_FILE (the password is never read from the environment)`},
		{"smtp password file missing", merge(smtp, env{"BINGLE_SMTP_PASSWORD_FILE": missing}), fmt.Sprintf("config: BINGLE_SMTP_PASSWORD_FILE: stat %s: no such file or directory", missing)},
		{"smtp password file is a directory", merge(smtp, env{"BINGLE_SMTP_PASSWORD_FILE": dir}), fmt.Sprintf("config: BINGLE_SMTP_PASSWORD_FILE: %s is not a regular file", dir)},
		{"smtp password file readable by others", merge(smtp, env{"BINGLE_SMTP_PASSWORD_FILE": loose}), fmt.Sprintf("config: BINGLE_SMTP_PASSWORD_FILE: %s is readable by group or others (mode 0644): run chmod 600 on it", loose)},
		{"smtp password file empty", merge(smtp, env{"BINGLE_SMTP_PASSWORD_FILE": empty}), fmt.Sprintf("config: BINGLE_SMTP_PASSWORD_FILE: %s is empty", empty)},

		{"translate model without url", env{"BINGLE_TRANSLATE_MODEL": "m"}, `config: BINGLE_TRANSLATE_MODEL needs BINGLE_TRANSLATE_URL`},
		{"translate timeout without url", env{"BINGLE_TRANSLATE_TIMEOUT": "5s"}, `config: BINGLE_TRANSLATE_TIMEOUT needs BINGLE_TRANSLATE_URL`},
		{"translate url", env{"BINGLE_TRANSLATE_URL": "ftp://x"}, `config: BINGLE_TRANSLATE_URL must be an http or https URL with a host and no login, query or fragment, got "ftp://x"`},
		{"translate without model", env{"BINGLE_TRANSLATE_URL": "http://127.0.0.1:11434"}, `config: BINGLE_TRANSLATE_URL needs BINGLE_TRANSLATE_MODEL, the model to ask for`},
		{"translate api", merge(tr, env{"BINGLE_TRANSLATE_API": "x"}), `config: BINGLE_TRANSLATE_API must be openai, got "x"`},
		{"translate workers", merge(tr, env{"BINGLE_TRANSLATE_WORKERS": "33"}), `config: BINGLE_TRANSLATE_WORKERS must be a whole number from 1 to 32, got "33"`},
		{"translate timeout", merge(tr, env{"BINGLE_TRANSLATE_TIMEOUT": "500ms"}), `config: BINGLE_TRANSLATE_TIMEOUT must be a duration from 1s to 5m, got "500ms"`},

		{"bot ladder time", env{"BINGLE_BOT_LADDER": "25:00"}, `config: BINGLE_BOT_LADDER must be a time of day in UTC, such as 00:00 or 03:30, or off, got "25:00"`},
		{"bot ladder games", env{"BINGLE_BOT_LADDER_GAMES": "101"}, `config: BINGLE_BOT_LADDER_GAMES must be a whole number from 1 to 100, got "101"`},
		{"bot ladder limit", env{"BINGLE_BOT_LADDER_LIMIT": "30s"}, `config: BINGLE_BOT_LADDER_LIMIT must be a duration from 1m to 12h, got "30s"`},
		{"batch workers", env{"BINGLE_BATCH_MAX_WORKERS": "1025"}, `config: BINGLE_BATCH_MAX_WORKERS must be a whole number from 1 to 1024, got "1025"`},
		{"batch games per day", env{"BINGLE_BATCH_GAMES_PER_DAY": "0"}, `config: BINGLE_BATCH_GAMES_PER_DAY must be a whole number from 1 to 100000000, got "0"`},
		{"batch time", env{"BINGLE_BATCH_MAX_TIME": "1s"}, `config: BINGLE_BATCH_MAX_TIME must be a duration from 1m to 720h, got "1s"`},
		{"live cpus", env{"BINGLE_LIVE_CPUS": "0"}, `config: BINGLE_LIVE_CPUS must be a whole number from 1 to 1024, got "0"`},

		{"stun", env{"BINGLE_RTC_STUN": "http://x"}, `config: BINGLE_RTC_STUN: "http://x" must be a URL starting with stun: or stuns:`},
		{"turn", env{"BINGLE_RTC_TURN_URLS": "stun:x"}, `config: BINGLE_RTC_TURN_URLS: "stun:x" must be a URL starting with turn: or turns:`},
		{"turn without secret", env{"BINGLE_RTC_TURN_URLS": "turn:x:3478"}, `config: BINGLE_RTC_TURN_URLS needs BINGLE_RTC_TURN_SECRET (coturn's static-auth-secret)`},
		{"turn secret without urls", env{"BINGLE_RTC_TURN_SECRET": "s"}, `config: BINGLE_RTC_TURN_SECRET needs BINGLE_RTC_TURN_URLS`},
		{"hsts", env{"BINGLE_TLS_HSTS_SECONDS": "-1"}, `config: BINGLE_TLS_HSTS_SECONDS must be a non-negative integer, got "-1"`},
		{"public url", env{"BINGLE_PUBLIC_URL": "games"}, `config: BINGLE_PUBLIC_URL: "games" must be an absolute http or https URL such as https://games.example.com`},

		{"metrics token short", env{"BINGLE_METRICS_TOKEN": "short"}, `config: BINGLE_METRICS_TOKEN must be at least 16 characters`},
		{"metrics token without listener", env{"BINGLE_METRICS_ADDR": "", "BINGLE_METRICS_TOKEN": "0123456789abcdef"}, `config: BINGLE_METRICS_TOKEN needs BINGLE_METRICS_ADDR (there is no listener to protect)`},
		{"metrics addr", env{"BINGLE_METRICS_ADDR": "nine"}, `config: BINGLE_METRICS_ADDR: "nine" must be host:port, such as 127.0.0.1:9095: address nine: missing port in address`},
		{"metrics addr off loopback", env{"BINGLE_METRICS_ADDR": ":9095"}, `config: BINGLE_METRICS_ADDR is ":9095", which is not on this machine's loopback interface, so BINGLE_METRICS_TOKEN must be set: everything that listener serves would otherwise be readable by anyone who can reach the port`},
		{"signup", env{"BINGLE_SIGNUP": "maybe"}, `config: BINGLE_SIGNUP must be open, invite or closed, got "maybe"`},
		{"session idle", env{"BINGLE_SESSION_IDLE": "x"}, `config: BINGLE_SESSION_IDLE must be a duration of an hour or more, such as 14d or 36h, got "x"`},
		{"session max", env{"BINGLE_SESSION_MAX": "30m"}, `config: BINGLE_SESSION_MAX must be a duration of an hour or more, such as 14d or 36h, got "30m"`},
		{"session idle over max", env{"BINGLE_SESSION_IDLE": "10d", "BINGLE_SESSION_MAX": "5d"}, `config: BINGLE_SESSION_IDLE (240h0m0s) is longer than BINGLE_SESSION_MAX (120h0m0s)`},
		{"auth mode", env{"BINGLE_AUTH_MODE": "open"}, `config: BINGLE_AUTH_MODE must be hybrid or closed, got "open"`},
		{"oidc without public url", env{"BINGLE_OIDC_PROVIDERS": "corp"}, `config: BINGLE_OIDC_PROVIDERS needs BINGLE_PUBLIC_URL: a provider sends people back to it, at /auth/oidc/<id>/callback`},
		{"oidc name", oidc(env{"BINGLE_OIDC_PROVIDERS": "9corp"}), `config: BINGLE_OIDC_PROVIDERS: "9corp" is not a provider name (a–z and digits, a letter first) or is there twice`},
		{"oidc twice", oidc(env{"BINGLE_OIDC_PROVIDERS": "corp,Corp"}), `config: BINGLE_OIDC_PROVIDERS: "Corp" is not a provider name (a–z and digits, a letter first) or is there twice`},
		{"oidc both secrets", oidc(env{"BINGLE_OIDC_CORP_CLIENT_SECRET_FILE": good}), `config: set BINGLE_OIDC_CORP_CLIENT_SECRET or BINGLE_OIDC_CORP_CLIENT_SECRET_FILE, not both`},
		{"oidc secret file", oidc(env{"BINGLE_OIDC_CORP_CLIENT_SECRET": "", "BINGLE_OIDC_CORP_CLIENT_SECRET_FILE": empty}), fmt.Sprintf("config: BINGLE_OIDC_CORP_CLIENT_SECRET_FILE: %s is empty", empty)},
		{"oidc issuer", oidc(env{"BINGLE_OIDC_CORP_ISSUER": "id"}), `config: BINGLE_OIDC_CORP_ISSUER must be the provider's issuer URL, got "id"`},
		{"oidc client", oidc(env{"BINGLE_OIDC_CORP_CLIENT_ID": ""}), `config: BINGLE_OIDC_CORP_CLIENT_ID and BINGLE_OIDC_CORP_CLIENT_SECRET are needed`},
		{"guest idle", env{"BINGLE_GUEST_IDLE": "1m"}, `config: BINGLE_GUEST_IDLE must be a duration of an hour or more, such as 90d or 720h, got "1m"`},
		{"slow request", env{"BINGLE_SLOW_REQUEST": "-1s"}, `config: BINGLE_SLOW_REQUEST must be a duration such as 250ms or 2s (0 turns the journal off), got "-1s"`},
		{"metrics sample", env{"BINGLE_METRICS_SAMPLE": "x"}, `config: BINGLE_METRICS_SAMPLE must be a duration such as 5m (0 keeps no history), got "x"`},
		{"client errors", env{"BINGLE_CLIENT_ERRORS": "maybe"}, `config: BINGLE_CLIENT_ERRORS must be on or off (1/0, on/off, true/false), got "maybe"`},
		{"metrics retain days", env{"BINGLE_METRICS_RETAIN_DAYS": "-1"}, `config: BINGLE_METRICS_RETAIN_DAYS must be a non-negative integer (0 keeps everything at full resolution), got "-1"`},
		{"debug room", env{"BINGLE_DEBUG_ROOM": "no"}, `config: BINGLE_DEBUG_ROOM: "no" is not a room code`},
		{"debug secrets", env{"BINGLE_DEBUG_SECRETS": "maybe"}, `config: BINGLE_DEBUG_SECRETS must be on or off (1/0, on/off, true/false), got "maybe"`},
		{"brand name", env{"BINGLE_BRAND_NAME": "!"}, `BINGLE_BRAND_NAME "!": use up to 40 letters, digits, spaces and . ' _ -, starting with a letter or digit`},
		{"brand icon type", env{"BINGLE_BRAND_ICON": "icon.gif"}, `BINGLE_BRAND_ICON "icon.gif": use an .svg, .png, .webp, .ico or .jpg file`},
		{"discord", env{"BINGLE_DISCORD_URL": "http://discord.gg/x"}, `BINGLE_DISCORD_URL "http://discord.gg/x": use an https link to discord.gg or discord.com, such as https://discord.gg/invite`},
		{"retention days", env{"BINGLE_RETENTION_DAYS": "-1"}, `config: BINGLE_RETENTION_DAYS must be a non-negative integer, got "-1"`},

		// Where two things are wrong, the earlier one in the order of the
		// start-up steps is the one reported.
		{"log level before format", env{"BINGLE_LOG_LEVEL": "loud", "BINGLE_LOG_FORMAT": "xml"}, `config: BINGLE_LOG_LEVEL must be debug, info, warn or error, got "loud"`},
		{"log before tls email", env{"BINGLE_LOG_FORMAT": "xml", "BINGLE_TLS_EMAIL": "nobody"}, `config: BINGLE_LOG_FORMAT must be text or json, got "xml"`},
		{"tls email before domain", env{"BINGLE_TLS_EMAIL": "nobody", "BINGLE_TLS_DOMAIN": "x"}, `config: BINGLE_TLS_EMAIL: "nobody" is not an email address`},
		{"domain before transport", env{"BINGLE_TLS_DOMAIN": "x", "BINGLE_DEV": "maybe"}, `config: BINGLE_TLS_DOMAIN: "x" must be a public DNS name such as games.example.com (not an IP address or a single label)`},
		{"transport before mail", env{"BINGLE_DEV": "maybe", "BINGLE_SMTP_PASSWORD_FILE": good}, `config: BINGLE_DEV must be on or off (1/0, on/off, true/false), got "maybe"`},
		{"mail before translate", env{"BINGLE_SMTP_PASSWORD_FILE": good, "BINGLE_TRANSLATE_MODEL": "m"}, `config: BINGLE_SMTP_PASSWORD_FILE needs BINGLE_SMTP_HOST`},
		{"translate before ladder", env{"BINGLE_TRANSLATE_MODEL": "m", "BINGLE_BOT_LADDER": "x"}, `config: BINGLE_TRANSLATE_MODEL needs BINGLE_TRANSLATE_URL`},
		{"ladder before batch", env{"BINGLE_BOT_LADDER": "x", "BINGLE_BATCH_QUEUE": "0"}, `config: BINGLE_BOT_LADDER must be a time of day in UTC, such as 00:00 or 03:30, or off, got "x"`},
		{"batch before cpus", env{"BINGLE_BATCH_QUEUE": "0", "BINGLE_LIVE_CPUS": "0"}, `config: BINGLE_BATCH_QUEUE must be a whole number from 1 to 10000, got "0"`},
		{"cpus before stun", env{"BINGLE_LIVE_CPUS": "0", "BINGLE_RTC_STUN": "x"}, `config: BINGLE_LIVE_CPUS must be a whole number from 1 to 1024, got "0"`},
		{"stun before turn", env{"BINGLE_RTC_STUN": "x", "BINGLE_RTC_TURN_URLS": "x"}, `config: BINGLE_RTC_STUN: "x" must be a URL starting with stun: or stuns:`},
		{"turn before hsts", env{"BINGLE_RTC_TURN_SECRET": "s", "BINGLE_TLS_HSTS_SECONDS": "x"}, `config: BINGLE_RTC_TURN_SECRET needs BINGLE_RTC_TURN_URLS`},
		{"hsts before public url", env{"BINGLE_TLS_HSTS_SECONDS": "x", "BINGLE_PUBLIC_URL": "x"}, `config: BINGLE_TLS_HSTS_SECONDS must be a non-negative integer, got "x"`},
		{"public url before metrics", env{"BINGLE_PUBLIC_URL": "x", "BINGLE_METRICS_TOKEN": "x"}, `config: BINGLE_PUBLIC_URL: "x" must be an absolute http or https URL such as https://games.example.com`},
		{"metrics before signup", env{"BINGLE_METRICS_TOKEN": "x", "BINGLE_SIGNUP": "x"}, `config: BINGLE_METRICS_TOKEN must be at least 16 characters`},
		{"signup before sessions", env{"BINGLE_SIGNUP": "x", "BINGLE_SESSION_IDLE": "x"}, `config: BINGLE_SIGNUP must be open, invite or closed, got "x"`},
		{"sessions before auth mode", env{"BINGLE_SESSION_IDLE": "x", "BINGLE_AUTH_MODE": "x"}, `config: BINGLE_SESSION_IDLE must be a duration of an hour or more, such as 14d or 36h, got "x"`},
		{"auth mode before oidc", env{"BINGLE_AUTH_MODE": "x", "BINGLE_OIDC_PROVIDERS": "corp"}, `config: BINGLE_AUTH_MODE must be hybrid or closed, got "x"`},
		{"oidc before guest idle", env{"BINGLE_OIDC_PROVIDERS": "corp", "BINGLE_GUEST_IDLE": "x"}, `config: BINGLE_OIDC_PROVIDERS needs BINGLE_PUBLIC_URL: a provider sends people back to it, at /auth/oidc/<id>/callback`},
		{"guest idle before slow request", env{"BINGLE_GUEST_IDLE": "x", "BINGLE_SLOW_REQUEST": "x"}, `config: BINGLE_GUEST_IDLE must be a duration of an hour or more, such as 90d or 720h, got "x"`},
		{"slow request before sample", env{"BINGLE_SLOW_REQUEST": "x", "BINGLE_METRICS_SAMPLE": "x"}, `config: BINGLE_SLOW_REQUEST must be a duration such as 250ms or 2s (0 turns the journal off), got "x"`},
		{"sample before client errors", env{"BINGLE_METRICS_SAMPLE": "x", "BINGLE_CLIENT_ERRORS": "x"}, `config: BINGLE_METRICS_SAMPLE must be a duration such as 5m (0 keeps no history), got "x"`},
		{"client errors before retain", env{"BINGLE_CLIENT_ERRORS": "x", "BINGLE_METRICS_RETAIN_DAYS": "x"}, `config: BINGLE_CLIENT_ERRORS must be on or off (1/0, on/off, true/false), got "x"`},
		{"retain before debug", env{"BINGLE_METRICS_RETAIN_DAYS": "x", "BINGLE_DEBUG_ROOM": "x"}, `config: BINGLE_METRICS_RETAIN_DAYS must be a non-negative integer (0 keeps everything at full resolution), got "x"`},
		{"debug before brand", env{"BINGLE_DEBUG_ROOM": "x", "BINGLE_BRAND_NAME": "!"}, `config: BINGLE_DEBUG_ROOM: "x" is not a room code`},
		{"brand before discord", env{"BINGLE_BRAND_NAME": "!", "BINGLE_DISCORD_URL": "x"}, `BINGLE_BRAND_NAME "!": use up to 40 letters, digits, spaces and . ' _ -, starting with a letter or digit`},
		{"discord before retention", env{"BINGLE_DISCORD_URL": "x", "BINGLE_RETENTION_DAYS": "x"}, `BINGLE_DISCORD_URL "x": use an https link to discord.gg or discord.com, such as https://discord.gg/invite`},
	} {
		t.Run(c.name, func(t *testing.T) {
			unsetBingleEnv(t)
			for k, v := range c.env {
				t.Setenv(k, v)
			}
			_, err := Load()
			if err == nil || err.Error() != c.want {
				t.Errorf("Load() error = %v\nwant %s", err, c.want)
			}
		})
	}
}

// TestLoad_EverythingSet sets every variable Load reads and checks the whole
// Config it makes, so a variable read into the wrong field, or not at all,
// shows.
func TestLoad_EverythingSet(t *testing.T) {
	unsetBingleEnv(t)
	pw := secretFile(t, "mailpw\n", 0o600)
	icon := filepath.Join(t.TempDir(), "icon.svg")
	if err := os.WriteFile(icon, []byte("<svg></svg>"), 0o600); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{
		"BINGLE_LOG_LEVEL": "warn", "BINGLE_LOG_FORMAT": "JSON", "BINGLE_ADDR": "127.0.0.1:9000", "BINGLE_DB_PATH": "/data/g.db",
		"BINGLE_TLS_SELFSIGNED": "1", "BINGLE_TLS_CACHE": "/data/c", "BINGLE_TLS_EMAIL": "Ops <ops@example.com>",
		"BINGLE_TRUST_PROXY": "on", "BINGLE_TLS_HSTS_SECONDS": "60", "BINGLE_PUBLIC_URL": "https://g.example.com/",
		"BINGLE_SMTP_HOST": "mail.example.com", "BINGLE_SMTP_PORT": "465", "BINGLE_SMTP_TLS": "tls", "BINGLE_SMTP_USER": "u",
		"BINGLE_SMTP_CA_FILE": "ca.pem", "BINGLE_SMTP_PASSWORD_FILE": pw, "BINGLE_MAIL_HOURLY_LIMIT": "3", "BINGLE_MAIL_DAILY_LIMIT": "30",
		"BINGLE_TRANSLATE_URL": "https://t.example.com/", "BINGLE_TRANSLATE_MODEL": "m", "BINGLE_TRANSLATE_WORKERS": "4", "BINGLE_TRANSLATE_TIMEOUT": "30s",
		"BINGLE_BOT_LADDER": "03:30", "BINGLE_BOT_LADDER_GAMES": "7", "BINGLE_BOT_LADDER_LIMIT": "2h",
		"BINGLE_BATCH_MAX_WORKERS": "2", "BINGLE_BATCH_MAX_MCTS_ITERATIONS": "3", "BINGLE_BATCH_MAX_MINIMAX_NODES": "4", "BINGLE_BATCH_MAX_PLIES": "5",
		"BINGLE_BATCH_MAX_GAMES": "6", "BINGLE_BATCH_MAX_EVENT_GAMES": "7", "BINGLE_BATCH_QUEUE": "8", "BINGLE_BATCH_QUEUED_PER_PLAYER": "9",
		"BINGLE_BATCH_STORED_PER_PLAYER": "10", "BINGLE_BATCH_GAMES_PER_DAY": "11", "BINGLE_BATCH_MAX_MCTS_PLAYOUT_PLIES": "12", "BINGLE_BATCH_MAX_TIME": "2h", "BINGLE_LIVE_CPUS": "6",
		"BINGLE_RTC_STUN": "stun:a:1,stuns:b:2", "BINGLE_RTC_TURN_URLS": "turn:c:3", "BINGLE_RTC_TURN_SECRET": "ts",
		"BINGLE_METRICS_ADDR": "[::1]:9", "BINGLE_METRICS_TOKEN": "0123456789abcdef", "BINGLE_METRICS_DB": "/data/m.db",
		"BINGLE_SIGNUP": "Invite", "BINGLE_SESSION_IDLE": "2h", "BINGLE_SESSION_MAX": "36h2m", "BINGLE_AUTH_MODE": "closed",
		"BINGLE_CAPS_FILE": " caps.yaml ", "BINGLE_PACKS": " /packs ", "BINGLE_CLIENT_BUILDS": " /builds ",
		"BINGLE_ADMIN_HANDLE": "boss", "BINGLE_ADMIN_EMAIL": "boss@example.com", "BINGLE_ADMIN_PASSWORD": "pw",
		"BINGLE_OIDC_PROVIDERS": "corp", "BINGLE_OIDC_CORP_ISSUER": "https://id.example.com", "BINGLE_OIDC_CORP_CLIENT_ID": "cid",
		"BINGLE_OIDC_CORP_CLIENT_SECRET": "cs", "BINGLE_OIDC_CORP_SCOPES": "openid groups", "BINGLE_OIDC_CORP_LABEL": "Corp",
		"BINGLE_GUEST_IDLE": "30d", "BINGLE_SLOW_REQUEST": "1s", "BINGLE_METRICS_SAMPLE": "1m", "BINGLE_CLIENT_ERRORS": "off",
		"BINGLE_METRICS_RETAIN_DAYS": "3", "BINGLE_DEBUG_GAMES": "Go, chess,", "BINGLE_DEBUG_DIR": " /dbg ", "BINGLE_DEBUG_ROOM": "abcd",
		"BINGLE_DEBUG_SECRETS": "1", "BINGLE_PARANOID": "true", "BINGLE_BRAND_NAME": "My Bingle", "BINGLE_BRAND_ICON": icon,
		"BINGLE_DISCORD_URL": "https://discord.gg/abc", "BINGLE_RETENTION_DAYS": "5",
	} {
		t.Setenv(k, v)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	// Secrets and the icon are compared by what they hold.
	if cfg.Mail.Password.Reveal() != "mailpw" || cfg.MetricsToken.Reveal() != "0123456789abcdef" || cfg.AdminPassword.Reveal() != "pw" ||
		cfg.RTCTurnSecret != "ts" || len(cfg.OIDC) != 1 || cfg.OIDC[0].ClientSecret.Reveal() != "cs" || string(cfg.Brand.Icon) != "<svg></svg>" {
		t.Errorf("secrets or icon wrong: %+v", cfg)
	}
	cfg.Mail.Password, cfg.MetricsToken, cfg.AdminPassword, cfg.OIDC[0].ClientSecret = Secret{}, Secret{}, Secret{}, Secret{}
	cfg.Brand.Icon = nil
	got := fmt.Sprintf("%+v", cfg)
	want := fmt.Sprintf("%+v", Config{
		Addr: "127.0.0.1:9000", DBPath: "/data/g.db", PublicURL: "https://g.example.com",
		TLSEmail: "ops@example.com", TLSCacheDir: "/data/c", TLSSelfSigned: true, TrustProxy: true, HSTSSeconds: 60,
		GuestIdle: 30 * 24 * time.Hour, Signup: "invite", SessionIdle: 2 * time.Hour, SessionMax: 36*time.Hour + 2*time.Minute,
		AdminHandle: "boss", AdminEmail: "boss@example.com", AuthMode: "closed", CapsFile: "caps.yaml", Packs: "/packs", ClientBuilds: "/builds",
		OIDC:     []OIDCProvider{{ID: "corp", Issuer: "https://id.example.com", ClientID: "cid", Scopes: []string{"openid", "groups"}, Label: "Corp"}},
		LogLevel: cfg.LogLevel, LogFormat: "json",
		MetricsAddr: "[::1]:9", MetricsDB: "/data/m.db", MetricsSample: time.Minute, MetricsRetainDays: 3, SlowRequest: time.Second,
		ClientErrors: false, RetentionDays: 5, LiveCPUs: 6,
		Mail:      Mail{Host: "mail.example.com", Port: 465, Mode: "tls", User: "u", From: "ops@example.com", CAFile: "ca.pem", HourlyLimit: 3, DailyLimit: 30},
		Translate: Translate{URL: "https://t.example.com", API: "openai", Model: "m", Workers: 4, Timeout: 30 * time.Second},
		BotLadder: BotLadder{At: 210, Games: 7, Limit: 2 * time.Hour},
		Batch: BatchLimits{Workers: 2, MCTSIterations: 3, MinimaxNodes: 4, MaxPlies: 5, Games: 6, EventGames: 7, Queue: 8, QueuedPerPlayer: 9,
			StoredPerPlayer: 10, GamesPerDay: 11, Time: 2 * time.Hour, MCTSPlayoutPlies: 12},
		RTCStun: []string{"stun:a:1", "stuns:b:2"}, RTCTurnURLs: []string{"turn:c:3"}, RTCTurnSecret: "ts",
		Debug: Debug{Games: []string{"go", "chess"}, Room: "ABCD", Secrets: true, Paranoid: true, Dir: "/dbg"},
		Brand: Brand{Name: "My Bingle", IconType: "image/svg+xml", DiscordURL: "https://discord.gg/abc"},
	})
	if got != want {
		t.Errorf("Config differs:\n got %s\nwant %s", got, want)
	}
}
