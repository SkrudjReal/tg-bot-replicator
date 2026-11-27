package config

import (
	"encoding/hex"
	"errors"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
)

type Config struct {
	Mode, HTTPAddr, StateDir, MiniAppURL string
	APIID                                int
	BotID                                int64
	APIHash, BotToken                    string
}

var botTokenFormat = regexp.MustCompile("^[1-9][0-9]*:[A-Za-z0-9_-]+$")

func env(key, fallback string) string {
	if s := os.Getenv(key); s != "" {
		return s
	}
	return fallback
}

func Load() (Config, error) {
	c := Config{
		Mode:       env("BOT_MODE", "offline"),
		HTTPAddr:   env("HTTP_ADDR", "127.0.0.1:8080"),
		StateDir:   env("STATE_DIR", ".state"),
		MiniAppURL: os.Getenv("MINI_APP_URL"),
		BotToken:   os.Getenv("TG_BOT_TOKEN"),
	}
	if _, _, err := net.SplitHostPort(c.HTTPAddr); err != nil {
		return Config{}, errors.New("HTTP_ADDR must be host:port")
	}
	if c.MiniAppURL != "" {
		u, err := url.Parse(c.MiniAppURL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
			return Config{}, errors.New("MINI_APP_URL must be an absolute HTTPS URL without credentials or fragment")
		}
	}
	if c.Mode == "offline" {
		return c, nil
	}
	if c.Mode != "telegram" {
		return Config{}, errors.New("BOT_MODE must be offline or telegram")
	}
	id, err := strconv.ParseInt(os.Getenv("TG_API_ID"), 10, 32)
	if err != nil || id <= 0 {
		return Config{}, errors.New("TG_API_ID must be a positive 32-bit integer")
	}
	c.APIID = int(id)
	c.APIHash = os.Getenv("TG_API_HASH")
	hash, err := hex.DecodeString(c.APIHash)
	if err != nil || len(hash) != 16 {
		return Config{}, errors.New("TG_API_HASH must contain 32 hexadecimal characters")
	}
	prefix, _, _ := strings.Cut(c.BotToken, ":")
	c.BotID, err = strconv.ParseInt(prefix, 10, 64)
	if err != nil || !botTokenFormat.MatchString(c.BotToken) {
		return Config{}, errors.New("TG_BOT_TOKEN must contain a positive bot ID and a token secret")
	}
	return c, nil
}
