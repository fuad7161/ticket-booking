// Package config loads and validates application settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Env is the deployment environment.
type Env string

const (
	EnvDev  Env = "dev"
	EnvProd Env = "prod"
)

// Config holds every setting the app needs. Load it once at startup.
type Config struct {
	Env     Env
	Addr    string // listen address, e.g. ":8082"
	BaseURL *url.URL
	// OwnDomain: BaseURL is the site's real address, not a temporary one. Only
	// then are other addresses sent to it, and search engines let in.
	OwnDomain bool
	LogLevel  slog.Level

	DatabaseURL    string
	DBMaxConns     int32
	MigrateOnStart bool

	SessionSecret string

	Mail Mail
	// Web push keys (`app vapid-keys` makes a pair). Empty: push is off.
	VAPIDPublicKey, VAPIDPrivateKey string

	ContactEmail    string // shown to people who need help; may be empty
	AlertWebhookURL string // errors are posted here (Slack, Discord); may be empty
	RetentionMonths int    // customers without a visit for this long are anonymized; 0: never

	// What a subscription costs and where owners send the money. An empty
	// SubscriptionPayTo means nobody has to pay and nothing closes.
	SubscriptionPayTo string
	SubscriptionPrice int // whole taka a month, for each business

	RequestTimeout  time.Duration
	ShutdownTimeout time.Duration
}

// Mail drivers.
const (
	MailOff     = "off"     // no emails: accounts work without them
	MailConsole = "console" // printed to the log, development only
	MailBrevo   = "brevo"   // really sent
)

// Mail is how account emails are sent.
type Mail struct {
	Driver       string
	Key          string // Brevo API key
	From         *mail.Address
	DailyLimit   int
	MonthlyLimit int // 0: none
}

// IsProd reports whether the app runs in production.
func (c Config) IsProd() bool { return c.Env == EnvProd }

// Load reads the config from the process environment.
func Load() (Config, error) { return LoadFrom(os.Getenv) }

// LoadFrom reads the config using getenv, so tests can pass a fake environment.
func LoadFrom(getenv func(string) string) (Config, error) {
	r := reader{getenv: getenv}

	cfg := Config{
		Env:             Env(r.str("APP_ENV", "dev")),
		Addr:            listenAddr(getenv),
		DatabaseURL:     r.str("DATABASE_URL", ""),
		DBMaxConns:      int32(r.int("DB_MAX_CONNS", 10)),
		MigrateOnStart:  r.bool("MIGRATE_ON_START", false),
		SessionSecret:   r.str("SESSION_SECRET", ""),
		RequestTimeout:  r.duration("REQUEST_TIMEOUT", 15*time.Second),
		ShutdownTimeout: r.duration("SHUTDOWN_TIMEOUT", 20*time.Second),
	}
	// Render sets RENDER_EXTERNAL_URL (https://<service>.onrender.com), so
	// BASE_URL is only needed there for a custom domain.
	cfg.BaseURL = r.url("BASE_URL", r.str("RENDER_EXTERNAL_URL", "http://localhost:8082"))
	cfg.OwnDomain = cfg.IsProd() && r.str("BASE_URL", "") != "" && cfg.BaseURL != nil && !strings.HasSuffix(cfg.BaseURL.Hostname(), ".onrender.com")
	cfg.LogLevel = r.logLevel("LOG_LEVEL", "info")

	if cfg.Env != EnvDev && cfg.Env != EnvProd {
		r.fail("APP_ENV must be %q or %q, got %q", EnvDev, EnvProd, cfg.Env)
	}
	if cfg.DatabaseURL == "" {
		r.fail("DATABASE_URL is required")
	}
	if cfg.DBMaxConns < 1 {
		r.fail("DB_MAX_CONNS must be at least 1")
	}
	if cfg.IsProd() {
		if len(cfg.SessionSecret) < 32 {
			r.fail("SESSION_SECRET must be at least 32 characters in prod")
		}
		if cfg.BaseURL != nil && cfg.BaseURL.Scheme != "https" {
			r.fail("BASE_URL must use https in prod")
		}
	}

	cfg.Mail = r.mail(cfg.IsProd())
	cfg.VAPIDPublicKey, cfg.VAPIDPrivateKey = r.str("VAPID_PUBLIC_KEY", ""), r.str("VAPID_PRIVATE_KEY", "")
	if (cfg.VAPIDPublicKey == "") != (cfg.VAPIDPrivateKey == "") {
		r.fail("set both VAPID_PUBLIC_KEY and VAPID_PRIVATE_KEY, or neither")
	}
	cfg.ContactEmail = r.str("CONTACT_EMAIL", "")
	if v := r.str("ALERT_WEBHOOK_URL", ""); v != "" {
		if u := r.url("ALERT_WEBHOOK_URL", ""); u != nil {
			cfg.AlertWebhookURL = u.String()
		}
	}
	if cfg.RetentionMonths = r.int("RETENTION_MONTHS", 24); cfg.RetentionMonths != 0 && cfg.RetentionMonths < 3 {
		r.fail("RETENTION_MONTHS must be 0 (never) or at least 3")
	}

	cfg.SubscriptionPayTo = strings.Trim(r.str("SUBSCRIPTION_PAY_TO", ""), `"`) // make keeps the quotes
	if cfg.SubscriptionPrice = r.int("SUBSCRIPTION_PRICE", 200); cfg.SubscriptionPrice < 1 || cfg.SubscriptionPrice > 1_000_000 {
		r.fail("SUBSCRIPTION_PRICE must be a price in taka, at least 1")
	}

	if len(r.errs) > 0 {
		return Config{}, fmt.Errorf("invalid config:\n  %w", errors.Join(r.errs...))
	}
	return cfg, nil
}

func (r *reader) mail(prod bool) Mail {
	def := MailConsole
	if prod {
		def = MailOff
	}
	m := Mail{
		Driver: r.str("MAIL_DRIVER", def), Key: r.str("BREVO_API_KEY", ""),
		DailyLimit: r.int("EMAIL_DAILY_LIMIT", 280), MonthlyLimit: r.int("EMAIL_MONTHLY_LIMIT", 0),
	}
	switch m.Driver {
	case MailOff:
	case MailConsole:
		if prod {
			r.fail("MAIL_DRIVER=console would write secret links to the logs in prod: use brevo or off")
		}
	case MailBrevo:
		if m.Key == "" {
			r.fail("BREVO_API_KEY is required with MAIL_DRIVER=brevo")
		} else if strings.HasPrefix(m.Key, "xsmtpsib-") {
			r.fail("BREVO_API_KEY holds an SMTP key: make an API key in Brevo, it starts with xkeysib-")
		}
		sender := r.str("EMAIL_FROM", "")
		// make keeps the quotes around a value in .env; a shell drops them.
		if s, ok := strings.CutPrefix(sender, `"`); ok && strings.HasSuffix(s, `"`) {
			sender = strings.TrimSuffix(s, `"`)
		}
		from, err := mail.ParseAddress(sender)
		if err != nil {
			r.fail("EMAIL_FROM must be an address like \"Name <no-reply@example.com>\" with MAIL_DRIVER=brevo")
		}
		m.From = from
		if m.DailyLimit < 1 || m.MonthlyLimit < 0 {
			r.fail("EMAIL_DAILY_LIMIT must be at least 1 and EMAIL_MONTHLY_LIMIT at least 0")
		}
	default:
		r.fail("MAIL_DRIVER must be brevo, console or off, got %q", m.Driver)
	}
	return m
}

// listenAddr picks the listen address: ADDR if set, else the PORT that hosts
// like Render inject, else :8082 for local development.
func listenAddr(getenv func(string) string) string {
	if v := strings.TrimSpace(getenv("ADDR")); v != "" {
		return v
	}
	if v := strings.TrimSpace(getenv("PORT")); v != "" {
		return ":" + v
	}
	return ":8082"
}

// reader collects every problem instead of stopping at the first, so one
// startup shows the full list of what to fix.
type reader struct {
	getenv func(string) string
	errs   []error
}

func (r *reader) fail(format string, args ...any) {
	r.errs = append(r.errs, fmt.Errorf(format, args...))
}

func (r *reader) str(key, def string) string {
	if v := strings.TrimSpace(r.getenv(key)); v != "" {
		return v
	}
	return def
}

func (r *reader) int(key string, def int) int {
	v := r.str(key, "")
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		r.fail("%s must be a whole number, got %q", key, v)
		return def
	}
	return n
}

func (r *reader) bool(key string, def bool) bool {
	v := r.str(key, "")
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		r.fail("%s must be true or false, got %q", key, v)
		return def
	}
	return b
}

func (r *reader) duration(key string, def time.Duration) time.Duration {
	v := r.str(key, "")
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		r.fail("%s must be a positive duration like 15s, got %q", key, v)
		return def
	}
	return d
}

func (r *reader) url(key, def string) *url.URL {
	v := r.str(key, def)
	u, err := url.Parse(v)
	if err != nil || u.Scheme == "" || u.Host == "" {
		r.fail("%s must be an absolute URL like https://example.com, got %q", key, v)
		return nil
	}
	return u
}

func (r *reader) logLevel(key, def string) slog.Level {
	v := r.str(key, def)
	var l slog.Level
	if err := l.UnmarshalText([]byte(v)); err != nil {
		r.fail("%s must be debug, info, warn or error, got %q", key, v)
		return slog.LevelInfo
	}
	return l
}
