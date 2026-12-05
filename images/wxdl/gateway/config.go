package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type config struct {
	listen       string
	upstreamBin  string
	upstreamPort int
	dataDir      string
	sphCookie    string
	token        string
	allowedHosts []string
	cacheTTL     time.Duration
	stopTimeout  time.Duration
}

const minTokenLength = 16

// loadConfig reads the WXDL_* environment. Secrets come from files, so they
// never sit in the process environment that upstream inherits.
func loadConfig(getenv func(string) string) (config, error) {
	cfg := config{
		listen:       envOr(getenv, "WXDL_LISTEN", ":8080"),
		upstreamBin:  envOr(getenv, "WXDL_UPSTREAM_BIN", "/app/wx_video_download"),
		dataDir:      envOr(getenv, "WXDL_DATA_DIR", "/data"),
		allowedHosts: splitList(envOr(getenv, "WXDL_ALLOWED_HOSTS", "finder.video.qq.com")),
		stopTimeout:  10 * time.Second,
	}

	port, err := strconv.Atoi(envOr(getenv, "WXDL_UPSTREAM_PORT", "2022"))
	if err != nil || port < 1 || port > 65535 {
		return config{}, errors.New("WXDL_UPSTREAM_PORT must be a port number")
	}
	cfg.upstreamPort = port

	ttl, err := time.ParseDuration(envOr(getenv, "WXDL_CACHE_TTL", "10m"))
	if err != nil || ttl < 0 {
		return config{}, errors.New("WXDL_CACHE_TTL must be a duration such as 10m")
	}
	cfg.cacheTTL = ttl

	if len(cfg.allowedHosts) == 0 {
		return config{}, errors.New("WXDL_ALLOWED_HOSTS must name at least one host")
	}

	if path := getenv("WXDL_SPH_COOKIE_FILE"); path != "" {
		cookie, err := readSecret(path)
		if err != nil {
			return config{}, fmt.Errorf("WXDL_SPH_COOKIE_FILE: %w", err)
		}
		cfg.sphCookie = cookie
	}

	if path := getenv("WXDL_TOKEN_FILE"); path != "" {
		token, err := readSecret(path)
		if err != nil {
			return config{}, fmt.Errorf("WXDL_TOKEN_FILE: %w", err)
		}
		if len(token) < minTokenLength {
			return config{}, fmt.Errorf("WXDL_TOKEN_FILE: the token must be at least %d characters", minTokenLength)
		}
		cfg.token = token
	}

	return cfg, nil
}

func envOr(getenv func(string) string, key, fallback string) string {
	if v := strings.TrimSpace(getenv(key)); v != "" {
		return v
	}
	return fallback
}

func splitList(s string) []string {
	var out []string
	for _, item := range strings.Split(s, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// readSecret returns a file's content without surrounding whitespace. It must be
// one non-empty line, since both secrets end up in a single HTTP header.
func readSecret(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	s := strings.TrimSpace(string(b))
	if s == "" {
		return "", errors.New("the file is empty")
	}
	if strings.ContainsAny(s, "\r\n") {
		return "", errors.New("the file must hold a single line")
	}
	return s, nil
}
