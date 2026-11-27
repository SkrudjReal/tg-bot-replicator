package config

import (
	"strings"
	"testing"
)

func TestModeValidation(t *testing.T) {
	for _, key := range []string{"BOT_MODE", "HTTP_ADDR", "TG_API_ID", "TG_API_HASH", "TG_BOT_TOKEN", "MINI_APP_URL", "STATE_DIR"} {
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
