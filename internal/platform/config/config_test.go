package config

import (
	"maps"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := LoadFrom(env(map[string]string{"DATABASE_URL": "postgres://x"}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Env != EnvDev || cfg.Addr != ":8082" || cfg.RequestTimeout != 15*time.Second {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.BaseURL.String() != "http://localhost:8082" {
		t.Fatalf("unexpected base URL: %s", cfg.BaseURL)
	}
}

func TestLoadReportsAllProblems(t *testing.T) {
	_, err := LoadFrom(env(map[string]string{
		"APP_ENV":      "prod",
		"DB_MAX_CONNS": "lots",
		"BASE_URL":     "http://example.com",
	}))
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{"DATABASE_URL is required", "DB_MAX_CONNS", "SESSION_SECRET", "https"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error should mention %q, got:\n%v", want, err)
		}
	}
}

func TestLoadProdValid(t *testing.T) {
	_, err := LoadFrom(env(map[string]string{
		"APP_ENV":        "prod",
		"DATABASE_URL":   "postgres://x",
		"BASE_URL":       "https://example.com",
		"SESSION_SECRET": strings.Repeat("s", 32),
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestLoadHostDefaults(t *testing.T) {
	tests := []struct {
		name     string
		env      map[string]string
		wantAddr string
		wantBase string
	}{
		{"local", map[string]string{}, ":8082", "http://localhost:8082"},
		{"render", map[string]string{"PORT": "10000", "RENDER_EXTERNAL_URL": "https://app.onrender.com"}, ":10000", "https://app.onrender.com"},
		{"explicit wins", map[string]string{"ADDR": ":9000", "PORT": "10000", "BASE_URL": "https://book.example.com", "RENDER_EXTERNAL_URL": "https://app.onrender.com"}, ":9000", "https://book.example.com"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.env["DATABASE_URL"] = "postgres://x"
			cfg, err := LoadFrom(env(tt.env))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if cfg.Addr != tt.wantAddr || cfg.BaseURL.String() != tt.wantBase {
				t.Fatalf("got addr %q base %q, want %q %q", cfg.Addr, cfg.BaseURL, tt.wantAddr, tt.wantBase)
			}
		})
	}
}

func TestMailSettings(t *testing.T) {
	prod := map[string]string{"APP_ENV": "prod", "DATABASE_URL": "x", "SESSION_SECRET": strings.Repeat("s", 32), "BASE_URL": "https://a.example"}
	load := func(extra ...string) (Config, error) {
		env := maps.Clone(prod)
		for i := 0; i < len(extra); i += 2 {
			env[extra[i]] = extra[i+1]
		}
		return LoadFrom(func(k string) string { return env[k] })
	}
	if c, err := load(); err != nil || c.Mail.Driver != MailOff || c.RetentionMonths != 24 {
		t.Errorf("an existing deployment must start as it is: %+v %v", c.Mail, err)
	}
	if c, err := load("APP_ENV", "dev"); err != nil || c.Mail.Driver != MailConsole {
		t.Errorf("dev: %+v %v", c.Mail, err)
	}
	brevo := []string{"MAIL_DRIVER", "brevo", "BREVO_API_KEY", "xkeysib-1", "EMAIL_FROM", "Site <no-reply@a.example>"}
	if c, err := load(brevo...); err != nil || c.Mail.From.Address != "no-reply@a.example" || c.Mail.DailyLimit != 280 {
		t.Errorf("brevo: %+v %v", c.Mail, err)
	}
	if c, err := load(append(brevo[:4:4], "EMAIL_FROM", `"Site <no-reply@a.example>"`)...); err != nil || c.Mail.From.Address != "no-reply@a.example" || c.Mail.From.Name != "Site" {
		t.Errorf("quoted sender: %+v %v", c.Mail, err)
	}
	for _, bad := range [][]string{
		{"MAIL_DRIVER", "console"}, {"MAIL_DRIVER", "brevo"}, {"MAIL_DRIVER", "x"}, append(brevo[:4:4], "EMAIL_FROM", "junk"),
		{"MAIL_DRIVER", "brevo", "BREVO_API_KEY", "xsmtpsib-1", "EMAIL_FROM", "a@a.example"},
		{"VAPID_PUBLIC_KEY", "x"}, {"RETENTION_MONTHS", "1"}, {"ALERT_WEBHOOK_URL", "x"},
	} {
		if _, err := load(bad...); err == nil {
			t.Errorf("%v was accepted", bad)
		}
	}
}

func TestOwnDomain(t *testing.T) {
	for _, tt := range []struct {
		env, base string
		want      bool
	}{
		{"prod", "https://book.example.com", true},
		{"prod", "", false}, // Render's own address
		{"prod", "https://app.onrender.com", false},
		{"dev", "https://book.example.com", false},
	} {
		cfg, err := LoadFrom(env(map[string]string{
			"APP_ENV": tt.env, "BASE_URL": tt.base, "RENDER_EXTERNAL_URL": "https://app.onrender.com",
			"DATABASE_URL": "postgres://x", "SESSION_SECRET": strings.Repeat("s", 32),
		}))
		if err != nil || cfg.OwnDomain != tt.want {
			t.Errorf("%s %q: %v, %v", tt.env, tt.base, cfg.OwnDomain, err)
		}
	}
}
