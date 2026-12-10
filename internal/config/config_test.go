package config

import (
	"strings"
	"testing"
)

func TestModeValidation(t *testing.T) {
	for _, key := range []string{"BOT_MODE", "HTTP_ADDR", "TG_API_ID", "TG_API_HASH", "TG_BOT_TOKEN", "MINI_APP_URL", "STATE_DIR", "TELEGRAM_BACKEND", "GTG_ENDPOINT", "GTG_DC", "GTG_SCHEMA_MODE"} {
		t.Setenv(key, "")
	}
	c, err := Load()
	if err != nil || c.Mode != "offline" || c.HTTPAddr != "127.0.0.1:8080" {
		t.Fatal("bad offline defaults", err)
	}
	t.Setenv("BOT_MODE", "telegram")
	if _, err := Load(); err == nil {
		t.Fatal("accepted missing credentials")
	}
	t.Setenv("TG_API_ID", "123")
	t.Setenv("TG_API_HASH", strings.Repeat("a", 32))
	t.Setenv("TG_BOT_TOKEN", "456:offline_only")
	c, err = Load()
	if err != nil || c.BotID != 456 {
		t.Fatal("invalid live config validation", err)
	}
	for _, url := range []string{"http://example.com/", "https://user@example.com/", "/relative", "https://"} {
		t.Setenv("MINI_APP_URL", url)
		if _, err := Load(); err == nil {
			t.Errorf("accepted %s", url)
		}
	}
}

func TestGTGBackendConfiguration(t *testing.T) {
	t.Setenv("BOT_MODE", "offline")
	t.Setenv("TELEGRAM_BACKEND", "gtg")
	t.Setenv("GTG_ENDPOINT", "127.0.0.1:12345")
	t.Setenv("GTG_DC", "2")
	t.Setenv("GTG_SCHEMA_MODE", "offline")
	c, err := Load()
	if err != nil || c.TelegramBackend != "gtg" || c.GTGDC != 2 || c.GTGSchemaMode != "offline" {
		t.Fatal("GTG config rejected", err)
	}
	for _, test := range []struct{ key, value string }{{"TELEGRAM_BACKEND", "unknown"}, {"GTG_DC", "6"}, {"GTG_ENDPOINT", "relative"}, {"GTG_SCHEMA_MODE", "latest"}} {
		old := test.value
		t.Run(test.key, func(t *testing.T) {
			t.Setenv(test.key, old)
			if _, err := Load(); err == nil {
				t.Fatal("invalid backend config accepted")
			}
		})
	}
}
