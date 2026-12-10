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
	TelegramBackend                      string
	GTGEndpoint                          string
	GTGDC                                int
	GTGSchemaMode                        string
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
		TelegramBackend: env("TELEGRAM_BACKEND", "gotd"),
		GTGEndpoint:     os.Getenv("GTG_ENDPOINT"),
		GTGSchemaMode:   env("GTG_SCHEMA_MODE", "track"),
		Mode:            env("BOT_MODE", "offline"),
		HTTPAddr:        env("HTTP_ADDR", "127.0.0.1:8080"),
		StateDir:        env("STATE_DIR", ".state"),
		MiniAppURL:      os.Getenv("MINI_APP_URL"),
		BotToken:        os.Getenv("TG_BOT_TOKEN"),
	}
	if c.TelegramBackend != "gotd" && c.TelegramBackend != "gtg" {
		return Config{}, errors.New("TELEGRAM_BACKEND must be gotd or gtg")
	}
	if c.TelegramBackend == "gtg" {
		var err error
		c.GTGDC, err = strconv.Atoi(env("GTG_DC", "2"))
		if err != nil || c.GTGDC < 1 || c.GTGDC > 5 {
			return Config{}, errors.New("GTG_DC must be from 1 to 5")
		}
		if c.GTGEndpoint != "" {
			if _, _, err := net.SplitHostPort(c.GTGEndpoint); err != nil {
				return Config{}, errors.New("GTG_ENDPOINT must be host:port")
			}
		}
		if c.GTGSchemaMode != "track" && c.GTGSchemaMode != "offline" && c.GTGSchemaMode != "pinned" {
			return Config{}, errors.New("GTG_SCHEMA_MODE must be track, offline or pinned")
		}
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
