package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func envFrom(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func writeFile(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestConfigDefaults(t *testing.T) {
	cfg, err := loadConfig(envFrom(nil))
	if err != nil {
		t.Fatal(err)
	}
	want := config{
		listen:       ":8080",
		upstreamBin:  "/app/wx_video_download",
		upstreamPort: 2022,
		dataDir:      "/data",
		allowedHosts: []string{"finder.video.qq.com"},
		cacheTTL:     10 * time.Minute,
		stopTimeout:  10 * time.Second,
	}
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("got %+v\nwant %+v", cfg, want)
	}
}

func TestConfigReadsSecretsFromFiles(t *testing.T) {
	cfg, err := loadConfig(envFrom(map[string]string{
		"WXDL_SPH_COOKIE_FILE": writeFile(t, "  a=1; b=\"2\"\n"),
		"WXDL_TOKEN_FILE":      writeFile(t, "0123456789abcdef\n"),
		"WXDL_ALLOWED_HOSTS":   " a.example , ,b.example:8443",
		"WXDL_UPSTREAM_PORT":   "3000",
		"WXDL_CACHE_TTL":       "90s",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.sphCookie != `a=1; b="2"` || cfg.token != "0123456789abcdef" {
		t.Errorf("cookie %q, token %q", cfg.sphCookie, cfg.token)
	}
	if !reflect.DeepEqual(cfg.allowedHosts, []string{"a.example", "b.example:8443"}) || cfg.upstreamPort != 3000 || cfg.cacheTTL != 90*time.Second {
		t.Errorf("got %+v", cfg)
	}
}

func TestConfigRefuses(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "absent")
	for name, tc := range map[string]struct {
		env  map[string]string
		want string
	}{
		"missing cookie file":  {map[string]string{"WXDL_SPH_COOKIE_FILE": missing}, "WXDL_SPH_COOKIE_FILE"},
		"empty cookie file":    {map[string]string{"WXDL_SPH_COOKIE_FILE": writeFile(t, " \n")}, "empty"},
		"two-line cookie file": {map[string]string{"WXDL_SPH_COOKIE_FILE": writeFile(t, "a=1\nb=2")}, "single line"},
		"short token":          {map[string]string{"WXDL_TOKEN_FILE": writeFile(t, "short")}, "at least 16"},
		"missing token file":   {map[string]string{"WXDL_TOKEN_FILE": missing}, "WXDL_TOKEN_FILE"},
		"bad port":             {map[string]string{"WXDL_UPSTREAM_PORT": "70000"}, "port"},
		"bad ttl":              {map[string]string{"WXDL_CACHE_TTL": "-1m"}, "duration"},
		"no hosts":             {map[string]string{"WXDL_ALLOWED_HOSTS": " , "}, "at least one host"},
	} {
		if _, err := loadConfig(envFrom(tc.env)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err %v, want one mentioning %q", name, err, tc.want)
		}
	}
}
