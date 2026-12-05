package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	upstreamConfigName = "config.yaml"
	// Upstream refuses to start while this file names a live process. In a
	// container the app always runs under the same PID, so a file left by a
	// SIGKILL names the new process itself and blocks every restart.
	upstreamPIDFileName = "wx_video_download.pid"
)

// upstreamConfig is wx_video_download's config file. JSON is valid YAML, and
// encoding/json quotes the cookie safely whatever characters it holds.
func upstreamConfig(cfg config) ([]byte, error) {
	doc := map[string]any{
		"workdir": cfg.dataDir,
		"api": map[string]any{
			"protocol": "http",
			"hostname": "127.0.0.1",
			"port":     cfg.upstreamPort,
		},
		"db":         map[string]any{"filepath": filepath.Join(cfg.dataDir, "data.db")},
		"download":   map[string]any{"dir": filepath.Join(cfg.dataDir, "Downloads")},
		"mcp":        map[string]any{"enabled": false},
		"cloudflare": map[string]any{"sphCookie": cfg.sphCookie},
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// prepareDataDir writes upstream's config, readable by its owner only, and
// removes a PID file a killed run left behind.
func prepareDataDir(cfg config) (string, error) {
	content, err := upstreamConfig(cfg)
	if err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(cfg.dataDir, ".config-*")
	if err != nil {
		return "", fmt.Errorf("write upstream config: %w", err)
	}
	_, werr := tmp.Write(content)
	cerr := tmp.Close()
	path := filepath.Join(cfg.dataDir, upstreamConfigName)
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(tmp.Name())
		return "", fmt.Errorf("write upstream config: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return "", fmt.Errorf("write upstream config: %w", err)
	}
	if err := os.Remove(filepath.Join(cfg.dataDir, upstreamPIDFileName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("remove stale PID file: %w", err)
	}
	return path, nil
}

// upstreamEnv passes the environment on without the gateway's own settings,
// and points HOME at the data directory, the only place upstream may write.
func upstreamEnv(environ []string, dataDir string) []string {
	out := make([]string, 0, len(environ)+1)
	for _, kv := range environ {
		if strings.HasPrefix(kv, "WXDL_") || strings.HasPrefix(kv, "HOME=") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "HOME="+dataDir)
}

func upstreamBase(cfg config) string {
	return fmt.Sprintf("http://127.0.0.1:%d", cfg.upstreamPort)
}

// run starts upstream and serves the gateway until ctx ends or upstream exits.
// Upstream exiting on its own is always an error, so the container restarts.
func run(ctx context.Context, cfg config, logger *slog.Logger) error {
	configPath, err := prepareDataDir(cfg)
	if err != nil {
		return err
	}

	ln, err := net.Listen("tcp", cfg.listen)
	if err != nil {
		return err
	}

	cmd := exec.Command(cfg.upstreamBin, "server", "--config", configPath, "--workdir", cfg.dataDir)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Env = upstreamEnv(os.Environ(), cfg.dataDir)
	if err := cmd.Start(); err != nil {
		ln.Close()
		return fmt.Errorf("start upstream: %w", err)
	}
	upstreamDone := make(chan error, 1)
	go func() { upstreamDone <- cmd.Wait() }()

	gw := newGateway(cfg, logger, upstreamBase(cfg), newCDNTransport())
	srv := &http.Server{Handler: gw.routes(), ReadHeaderTimeout: 10 * time.Second}
	serveDone := make(chan error, 1)
	go func() { serveDone <- srv.Serve(ln) }()

	logger.Info("started",
		"listen", ln.Addr().String(),
		"upstream", upstreamBase(cfg),
		"upstream_pid", cmd.Process.Pid,
		"data_dir", cfg.dataDir,
		"sph_cookie", cfg.sphCookie != "",
		"token", cfg.token != "",
		"allowed_hosts", strings.Join(cfg.allowedHosts, ","),
		"cache_ttl", cfg.cacheTTL.String(),
	)

	var result error
	select {
	case <-ctx.Done():
		logger.Info("stopping")
	case err := <-upstreamDone:
		shutdown(srv)
		return fmt.Errorf("upstream exited: %v", describeExit(err))
	case err := <-serveDone:
		result = fmt.Errorf("serve: %w", err)
	}

	shutdown(srv)
	_ = cmd.Process.Signal(syscall.SIGTERM)
	select {
	case err := <-upstreamDone:
		if err != nil && result == nil {
			result = fmt.Errorf("upstream stopped: %v", describeExit(err))
		}
	case <-time.After(cfg.stopTimeout):
		_ = cmd.Process.Kill()
		<-upstreamDone
		if result == nil {
			result = fmt.Errorf("upstream did not stop within %s", cfg.stopTimeout)
		}
	}
	return result
}

func describeExit(err error) string {
	if err == nil {
		return "exit status 0"
	}
	return err.Error()
}

// shutdown lets short requests finish, then cuts off streams still running.
func shutdown(srv *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		srv.Close()
	}
}
