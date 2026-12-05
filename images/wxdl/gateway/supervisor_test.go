package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestMain lets the test binary stand in for wx_video_download: run with
// FAKE_UPSTREAM_MODE set, it behaves as upstream's server mode does where the
// gateway depends on it.
func TestMain(m *testing.M) {
	if mode := os.Getenv("FAKE_UPSTREAM_MODE"); mode != "" {
		os.Exit(fakeUpstream(mode, os.Args[1:]))
	}
	os.Exit(m.Run())
}

type fakeRecord struct {
	Args    []string `json:"args"`
	Home    string   `json:"home"`
	WXDLEnv []string `json:"wxdl_env"`
	PID     int      `json:"pid"`
}

func fakeUpstream(mode string, args []string) int {
	if len(args) != 5 || args[0] != "server" || args[1] != "--config" || args[3] != "--workdir" {
		fmt.Fprintln(os.Stderr, "fake upstream: unexpected arguments", args)
		return 64
	}
	var cfg struct {
		API struct {
			Hostname string `json:"hostname"`
			Port     int    `json:"port"`
		} `json:"api"`
	}
	raw, err := os.ReadFile(args[2])
	if err != nil || json.Unmarshal(raw, &cfg) != nil {
		fmt.Fprintln(os.Stderr, "fake upstream: unreadable config", err)
		return 65
	}
	rec := fakeRecord{Args: args, Home: os.Getenv("HOME"), PID: os.Getpid()}
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "WXDL_") {
			rec.WXDLEnv = append(rec.WXDLEnv, kv)
		}
	}
	if b, err := json.Marshal(rec); err == nil {
		os.WriteFile(os.Getenv("FAKE_UPSTREAM_RECORD"), b, 0o600)
	}

	// As upstream does: refuse to start while the PID file names a live
	// process, and exit 0 when refusing.
	pidFile := filepath.Join(args[4], upstreamPIDFileName)
	if b, err := os.ReadFile(pidFile); err == nil {
		if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && pid > 0 && syscall.Kill(pid, 0) == nil {
			fmt.Fprintf(os.Stderr, "fake upstream: already running, PID: %d\n", pid)
			return 0
		}
	}
	if mode == "exit3" {
		return 3
	}
	os.WriteFile(pidFile, []byte(strconv.Itoa(os.Getpid())), 0o644)

	term := make(chan os.Signal, 1)
	if mode == "ignore-term" {
		signal.Ignore(syscall.SIGTERM)
	} else {
		signal.Notify(term, syscall.SIGTERM)
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(cfg.API.Hostname, strconv.Itoa(cfg.API.Port)))
	if err != nil {
		fmt.Fprintln(os.Stderr, "fake upstream:", err)
		return 66
	}
	go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"code":0,"msg":"ok"}`)
	}))
	// In ignore-term mode nothing is ever sent on term, so only SIGKILL ends it.
	<-term
	os.Remove(pidFile)
	return 0
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

type supervised struct {
	cfg    config
	record string
	cancel context.CancelFunc
	done   chan error
}

func startSupervised(t *testing.T, mode, cookie string, stopTimeout time.Duration) *supervised {
	t.Helper()
	s := &supervised{done: make(chan error, 1), record: filepath.Join(t.TempDir(), "record.json")}
	s.cfg = config{
		listen:       fmt.Sprintf("127.0.0.1:%d", freePort(t)),
		upstreamBin:  os.Args[0],
		upstreamPort: freePort(t),
		dataDir:      t.TempDir(),
		sphCookie:    cookie,
		allowedHosts: []string{"finder.video.qq.com"},
		cacheTTL:     time.Minute,
		stopTimeout:  stopTimeout,
	}
	// A PID file naming a live process, as a killed run leaves behind.
	if err := os.WriteFile(filepath.Join(s.cfg.dataDir, upstreamPIDFileName), []byte(strconv.Itoa(os.Getpid())), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_UPSTREAM_MODE", mode)
	t.Setenv("FAKE_UPSTREAM_RECORD", s.record)
	t.Setenv("WXDL_TOKEN_FILE", "/must/not/reach/upstream")
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	t.Cleanup(cancel)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	go func() { s.done <- run(ctx, s.cfg, logger) }()
	return s
}

func (s *supervised) waitHealthy(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-s.done:
			t.Fatalf("run returned before the gateway was healthy: %v", err)
		default:
		}
		if resp, err := http.Get("http://" + s.cfg.listen + "/healthz"); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the gateway was not healthy within 15s")
}

func (s *supervised) wait(t *testing.T) error {
	t.Helper()
	select {
	case err := <-s.done:
		return err
	case <-time.After(15 * time.Second):
		t.Fatal("run did not return within 15s")
		return nil
	}
}

func TestRunStartsUpstreamOverAStalePIDFileAndStops(t *testing.T) {
	cookie := `a=1; b="two" \ & <c>`
	s := startSupervised(t, "serve", cookie, 5*time.Second)
	s.waitHealthy(t)

	path := filepath.Join(s.cfg.dataDir, upstreamConfigName)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("config mode %o, want 600", perm)
	}
	raw, _ := os.ReadFile(path)
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("config is not JSON: %v", err)
	}
	want := map[string]any{
		"workdir":    s.cfg.dataDir,
		"api":        map[string]any{"protocol": "http", "hostname": "127.0.0.1", "port": float64(s.cfg.upstreamPort)},
		"db":         map[string]any{"filepath": filepath.Join(s.cfg.dataDir, "data.db")},
		"download":   map[string]any{"dir": filepath.Join(s.cfg.dataDir, "Downloads")},
		"mcp":        map[string]any{"enabled": false},
		"cloudflare": map[string]any{"sphCookie": cookie},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("config\n got %v\nwant %v", got, want)
	}

	var rec fakeRecord
	b, _ := os.ReadFile(s.record)
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatal(err)
	}
	wantArgs := []string{"server", "--config", path, "--workdir", s.cfg.dataDir}
	if !reflect.DeepEqual(rec.Args, wantArgs) || rec.Home != s.cfg.dataDir || len(rec.WXDLEnv) != 0 {
		t.Errorf("upstream ran with %+v", rec)
	}

	s.cancel()
	if err := s.wait(t); err != nil {
		t.Errorf("run returned %v after a stop, want nil", err)
	}
	if _, err := os.Stat(filepath.Join(s.cfg.dataDir, upstreamPIDFileName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the PID file is still there after a clean stop: %v", err)
	}
}

func TestRunFailsWhenUpstreamExits(t *testing.T) {
	s := startSupervised(t, "exit3", "", 5*time.Second)
	err := s.wait(t)
	if err == nil || !strings.Contains(err.Error(), "exit status 3") {
		t.Errorf("run returned %v, want an error naming exit status 3", err)
	}
}

func TestRunKillsUpstreamThatIgnoresSIGTERM(t *testing.T) {
	s := startSupervised(t, "ignore-term", "", 500*time.Millisecond)
	s.waitHealthy(t)
	var rec fakeRecord
	b, _ := os.ReadFile(s.record)
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatal(err)
	}
	s.cancel()
	err := s.wait(t)
	if err == nil || !strings.Contains(err.Error(), "did not stop") {
		t.Errorf("run returned %v, want an error saying upstream did not stop", err)
	}
	if syscall.Kill(rec.PID, 0) == nil {
		t.Errorf("upstream (PID %d) is still running", rec.PID)
	}
}

func TestUpstreamEnv(t *testing.T) {
	got := upstreamEnv([]string{"PATH=/bin", "HOME=/root", "WXDL_TOKEN_FILE=/x", "WXDL_LISTEN=:1", "TZ=UTC"}, "/data")
	want := []string{"PATH=/bin", "TZ=UTC", "HOME=/data"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
