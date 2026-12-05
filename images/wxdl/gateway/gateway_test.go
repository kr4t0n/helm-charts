package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const testLink = "https://weixin.qq.com/sph/AbC_d-1"

var (
	h264Body = bytes.Repeat([]byte("h264-video-bytes"), 4096)
	h265Body = bytes.Repeat([]byte("h265"), 4096)
)

// cdn is a fake WeChat CDN over TLS that serves files with range support.
type cdn struct {
	srv    *httptest.Server
	hits   map[string]*atomic.Int32
	ranges chan string
	status atomic.Int32 // when set, every path answers with this status
	// slowEnded receives once the /slow handler sees its request end.
	slowEnded chan struct{}
}

func newCDN(t *testing.T) *cdn {
	c := &cdn{hits: map[string]*atomic.Int32{}, ranges: make(chan string, 64), slowEnded: make(chan struct{}, 1)}
	for _, p := range []string{"/h264.mp4", "/h265.mp4", "/redirect", "/slow"} {
		c.hits[p] = &atomic.Int32{}
	}
	c.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h, ok := c.hits[r.URL.Path]; ok {
			h.Add(1)
		}
		select {
		case c.ranges <- r.Header.Get("Range"):
		default:
		}
		if s := c.status.Load(); s != 0 {
			w.WriteHeader(int(s))
			return
		}
		switch r.URL.Path {
		case "/h264.mp4":
			w.Header().Set("Set-Cookie", "cdn=1")
			http.ServeContent(w, r, "v.mp4", time.Time{}, bytes.NewReader(h264Body))
		case "/h265.mp4":
			http.ServeContent(w, r, "v.mp4", time.Time{}, bytes.NewReader(h265Body))
		case "/redirect":
			http.Redirect(w, r, r.URL.Query().Get("to"), http.StatusFound)
		case "/slow":
			w.Header().Set("Content-Type", "video/mp4")
			w.Write(make([]byte, 64<<10))
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			c.slowEnded <- struct{}{}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(c.srv.Close)
	return c
}

func (c *cdn) url(path string) string { return c.srv.URL + path }

// upstream is a fake wx_video_download API with a programmable parse_sph answer.
type upstream struct {
	srv        *httptest.Server
	parseCalls atomic.Int32
	mu         sync.Mutex
	answer     func(link string) any
	delay      time.Duration
	statusCode atomic.Int32
}

func newUpstream(t *testing.T, answer func(link string) any) *upstream {
	u := &upstream{answer: answer}
	u.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/status":
			json.NewEncoder(w).Encode(map[string]any{"code": u.statusCode.Load(), "msg": "ok"})
		case "/api/channels/parse_sph":
			u.parseCalls.Add(1)
			u.mu.Lock()
			answer, delay := u.answer, u.delay
			u.mu.Unlock()
			time.Sleep(delay)
			json.NewEncoder(w).Encode(answer(r.URL.Query().Get("url")))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(u.srv.Close)
	return u
}

func (u *upstream) setAnswer(answer func(string) any) {
	u.mu.Lock()
	u.answer = answer
	u.mu.Unlock()
}

func (u *upstream) setDelay(d time.Duration) {
	u.mu.Lock()
	u.delay = d
	u.mu.Unlock()
}

func feed(videoURL, h264, h265 string) any {
	info := map[string]any{"description": "a post"}
	if videoURL != "" {
		info["videoUrl"] = videoURL
	}
	if h264 != "" {
		info["h264VideoInfo"] = map[string]any{"videoUrl": h264}
	}
	if h265 != "" {
		info["h265VideoInfo"] = map[string]any{"videoUrl": h265}
	}
	return map[string]any{"code": 0, "msg": "成功", "data": map[string]any{"data": map[string]any{"feedInfo": info}}}
}

type harness struct {
	gw        *gateway
	srv       *httptest.Server
	cdn       *cdn
	upstream  *upstream
	logs      *bytes.Buffer
	clock     *fakeClock
	transport *forbidTransport
}

// forbidTransport answers 403 for one URL, as the CDN does for an expired
// signed URL, and passes everything else on.
type forbidTransport struct {
	mu   sync.Mutex
	url  string
	next http.RoundTripper
}

func (f *forbidTransport) forbid(u string) {
	f.mu.Lock()
	f.url = u
	f.mu.Unlock()
}

func (f *forbidTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	forbidden := f.url != "" && r.URL.String() == f.url
	f.mu.Unlock()
	if forbidden {
		return &http.Response{StatusCode: http.StatusForbidden, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}, Request: r}, nil
	}
	return f.next.RoundTrip(r)
}

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func newHarness(t *testing.T, token string, extraHosts ...string) *harness {
	t.Helper()
	h := &harness{cdn: newCDN(t), logs: &bytes.Buffer{}, clock: &fakeClock{now: time.Unix(1_700_000_000, 0)}}
	h.upstream = newUpstream(t, func(string) any {
		return feed(h.cdn.url("/h264.mp4"), h.cdn.url("/h264.mp4"), h.cdn.url("/h265.mp4"))
	})
	cfg := config{
		allowedHosts: append([]string{h.cdn.srv.Listener.Addr().String()}, extraHosts...),
		cacheTTL:     10 * time.Minute,
		token:        token,
	}
	logger := slog.New(slog.NewTextHandler(&lockedWriter{w: h.logs}, nil))
	h.transport = &forbidTransport{next: h.cdn.srv.Client().Transport}
	h.gw = newGateway(cfg, logger, h.upstream.srv.URL, h.transport)
	h.gw.cache = newLinkCache(cfg.cacheTTL, maxCacheItems, h.clock.Now)
	h.srv = httptest.NewServer(h.gw.routes())
	t.Cleanup(h.srv.Close)
	return h
}

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func (h *harness) do(t *testing.T, method, link string, extra url.Values, header http.Header) (*http.Response, []byte) {
	t.Helper()
	q := url.Values{"url": {link}}
	for k, v := range extra {
		q[k] = v
	}
	req, err := http.NewRequest(method, h.srv.URL+"/v1/stream?"+q.Encode(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range header {
		req.Header[k] = v
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, body
}

func TestStreamWholeVideo(t *testing.T) {
	h := newHarness(t, "")
	resp, body := h.do(t, http.MethodGet, testLink, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d, body %q", resp.StatusCode, body)
	}
	if !bytes.Equal(body, h264Body) {
		t.Fatalf("body differs from the CDN's file: %d bytes", len(body))
	}
	for k, want := range map[string]string{
		"Content-Type":        "video/mp4",
		"Content-Length":      fmt.Sprint(len(h264Body)),
		"Accept-Ranges":       "bytes",
		"Content-Disposition": `inline; filename="AbC_d-1.mp4"`,
		"Set-Cookie":          "",
	} {
		if got := resp.Header.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
}

func TestStreamPassesRange(t *testing.T) {
	h := newHarness(t, "")
	resp, body := h.do(t, http.MethodGet, testLink, nil, http.Header{"Range": {"bytes=10-19"}})
	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if want := fmt.Sprintf("bytes 10-19/%d", len(h264Body)); resp.Header.Get("Content-Range") != want {
		t.Errorf("Content-Range = %q, want %q", resp.Header.Get("Content-Range"), want)
	}
	if !bytes.Equal(body, h264Body[10:20]) {
		t.Errorf("body = %q, want %q", body, h264Body[10:20])
	}
	if got := <-h.cdn.ranges; got != "bytes=10-19" {
		t.Errorf("the CDN got Range %q", got)
	}
}

func TestStreamHead(t *testing.T) {
	h := newHarness(t, "")
	resp, body := h.do(t, http.MethodHead, testLink, nil, nil)
	if resp.StatusCode != http.StatusOK || len(body) != 0 {
		t.Fatalf("status %d, %d body bytes", resp.StatusCode, len(body))
	}
	if got := resp.Header.Get("Content-Length"); got != fmt.Sprint(len(h264Body)) {
		t.Errorf("Content-Length = %q", got)
	}
}

func TestCodecChoice(t *testing.T) {
	for _, tc := range []struct {
		name            string
		video, h264, h5 string
		codec           string
		want            []byte
	}{
		{"default is h264", "", "/h264.mp4", "/h265.mp4", "", h264Body},
		{"h264 asked", "", "/h264.mp4", "/h265.mp4", "h264", h264Body},
		{"h265 asked", "", "/h264.mp4", "/h265.mp4", "h265", h265Body},
		{"h265 asked but absent", "", "/h264.mp4", "", "h265", h264Body},
		{"only feedInfo.videoUrl", "/h264.mp4", "", "", "", h264Body},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, "")
			abs := func(p string) string {
				if p == "" {
					return ""
				}
				return h.cdn.url(p)
			}
			h.upstream.setAnswer(func(string) any { return feed(abs(tc.video), abs(tc.h264), abs(tc.h5)) })
			resp, body := h.do(t, http.MethodGet, testLink, url.Values{"codec": {tc.codec}}, nil)
			if resp.StatusCode != http.StatusOK || !bytes.Equal(body, tc.want) {
				t.Fatalf("status %d, %d bytes, want %d bytes", resp.StatusCode, len(body), len(tc.want))
			}
		})
	}
}

func TestRejectsBadInput(t *testing.T) {
	h := newHarness(t, "")
	for _, link := range []string{
		"",
		"http://weixin.qq.com/sph/abc",
		"https://evil.example/sph/abc",
		"https://weixin.qq.com.evil.example/sph/abc",
		"https://weixin.qq.com/sph/abc?x=1",
		"https://weixin.qq.com/sph/abc/def",
		"https://weixin.qq.com/sph/../abc",
		"https://weixin.qq.com/sph/a\"b",
		"https://channels.weixin.qq.com/web/pages/feed?oid=1&nid=2",
	} {
		if resp, _ := h.do(t, http.MethodGet, link, nil, nil); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("url %q: status %d, want 400", link, resp.StatusCode)
		}
	}
	if resp, _ := h.do(t, http.MethodGet, testLink, url.Values{"codec": {"av1"}}, nil); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("codec av1: status %d, want 400", resp.StatusCode)
	}
	if n := h.upstream.parseCalls.Load(); n != 0 {
		t.Errorf("upstream was asked %d times", n)
	}
}

func TestTrailingSlashSharesTheCache(t *testing.T) {
	h := newHarness(t, "")
	h.do(t, http.MethodGet, testLink, nil, nil)
	h.do(t, http.MethodGet, testLink+"/", nil, nil)
	if n := h.upstream.parseCalls.Load(); n != 1 {
		t.Errorf("upstream was asked %d times, want 1", n)
	}
}

func TestUpstreamFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer any
		want   string
	}{
		{"error code", map[string]any{"code": 400, "msg": "please initialize the client socket connection first"}, "please initialize the client socket connection first"},
		{"no video URL", feed("", "", ""), "no video URL"},
		{"not JSON", "<html>", "not JSON"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, "")
			h.upstream.setAnswer(func(string) any { return tc.answer })
			resp, body := h.do(t, http.MethodGet, testLink, nil, nil)
			if resp.StatusCode != http.StatusBadGateway || !strings.Contains(string(body), tc.want) {
				t.Fatalf("status %d, body %q", resp.StatusCode, body)
			}
			if n := h.cdn.hits["/h264.mp4"].Load(); n != 0 {
				t.Errorf("the CDN was asked %d times", n)
			}
		})
	}
}

func TestRefusesVideoURLsOffTheAllowlist(t *testing.T) {
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("a host off the allowlist was asked for %s", r.URL)
	}))
	defer other.Close()
	h := newHarness(t, "")
	plain := strings.Replace(h.cdn.url("/h264.mp4"), "https://", "http://", 1)
	userinfo := strings.Replace(h.cdn.url("/h264.mp4"), "https://", "https://user:pass@", 1)
	for name, bad := range map[string]any{
		"other host":       feed("", other.URL+"/h264.mp4", ""),
		"plain http":       feed("", plain, ""),
		"userinfo":         feed("", userinfo, ""),
		"other host h265":  feed("", h.cdn.url("/h264.mp4"), other.URL+"/h265.mp4"),
		"redirect to host": feed("", h.cdn.url("/redirect?to="+url.QueryEscape(other.URL+"/x")), ""),
	} {
		t.Run(name, func(t *testing.T) {
			h.gw.cache.drop("https://weixin.qq.com/sph/AbC_d-1")
			h.upstream.setAnswer(func(string) any { return bad })
			resp, body := h.do(t, http.MethodGet, testLink, nil, nil)
			if resp.StatusCode != http.StatusBadGateway || !strings.Contains(string(body), "allowed host") {
				t.Fatalf("status %d, body %q", resp.StatusCode, body)
			}
		})
	}
}

func TestCacheKeepsResolutionsForTheTTL(t *testing.T) {
	h := newHarness(t, "")
	h.do(t, http.MethodGet, testLink, nil, nil)
	h.do(t, http.MethodGet, testLink, nil, http.Header{"Range": {"bytes=0-9"}})
	if n := h.upstream.parseCalls.Load(); n != 1 {
		t.Fatalf("upstream was asked %d times within the TTL, want 1", n)
	}
	h.clock.advance(10*time.Minute + time.Second)
	h.do(t, http.MethodGet, testLink, nil, nil)
	if n := h.upstream.parseCalls.Load(); n != 2 {
		t.Fatalf("upstream was asked %d times after the TTL, want 2", n)
	}
}

func TestConcurrentRequestsShareOneResolution(t *testing.T) {
	h := newHarness(t, "")
	h.upstream.setDelay(200 * time.Millisecond)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, _ := h.do(t, http.MethodGet, testLink, nil, http.Header{"Range": {"bytes=0-99"}})
			if resp.StatusCode != http.StatusPartialContent {
				t.Errorf("status %d", resp.StatusCode)
			}
		}()
	}
	wg.Wait()
	if n := h.upstream.parseCalls.Load(); n != 1 {
		t.Errorf("upstream was asked %d times, want 1", n)
	}
}

func TestExpiredCachedURLIsResolvedAgain(t *testing.T) {
	h := newHarness(t, "")
	h.do(t, http.MethodGet, testLink, nil, nil)
	// The cached URL now answers 403; the fresh one serves the h265 file.
	h.transport.forbid(h.cdn.url("/h264.mp4"))
	h.upstream.setAnswer(func(string) any { return feed("", h.cdn.url("/h265.mp4"), "") })
	resp, body := h.do(t, http.MethodGet, testLink, nil, nil)
	if resp.StatusCode != http.StatusOK || !bytes.Equal(body, h265Body) {
		t.Fatalf("status %d, %d bytes", resp.StatusCode, len(body))
	}
	if n := h.upstream.parseCalls.Load(); n != 2 {
		t.Errorf("upstream was asked %d times, want 2", n)
	}
}

func TestFreshURLRefusedIsNotRetried(t *testing.T) {
	h := newHarness(t, "")
	h.cdn.status.Store(http.StatusForbidden)
	resp, body := h.do(t, http.MethodGet, testLink, nil, nil)
	if resp.StatusCode != http.StatusBadGateway || !strings.Contains(string(body), "403") {
		t.Fatalf("status %d, body %q", resp.StatusCode, body)
	}
	if n := h.upstream.parseCalls.Load(); n != 1 {
		t.Errorf("upstream was asked %d times, want 1", n)
	}
}

func TestCDNStatuses(t *testing.T) {
	for _, tc := range []struct{ cdn, want int }{
		{http.StatusRequestedRangeNotSatisfiable, http.StatusRequestedRangeNotSatisfiable},
		{http.StatusInternalServerError, http.StatusBadGateway},
		{http.StatusNotFound, http.StatusBadGateway},
	} {
		h := newHarness(t, "")
		h.cdn.status.Store(int32(tc.cdn))
		if resp, _ := h.do(t, http.MethodGet, testLink, nil, nil); resp.StatusCode != tc.want {
			t.Errorf("CDN %d: status %d, want %d", tc.cdn, resp.StatusCode, tc.want)
		}
	}
}

func TestErrorsLeaveOutTheSignedURL(t *testing.T) {
	closed := httptest.NewTLSServer(http.NotFoundHandler())
	addr := closed.Listener.Addr().String()
	closed.Close()
	h := newHarness(t, "", addr)
	h.upstream.setAnswer(func(string) any { return feed("", "https://"+addr+"/v.mp4?token=SECRET-TOKEN&sign=SECRET-SIGN", "") })
	resp, body := h.do(t, http.MethodGet, testLink, nil, nil)
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status %d", resp.StatusCode)
	}
	for name, text := range map[string]string{"response": string(body), "log": h.logs.String()} {
		if strings.Contains(text, "SECRET") {
			t.Errorf("the %s holds the signed URL: %q", name, text)
		}
	}
	if !strings.Contains(h.logs.String(), "status=502") {
		t.Errorf("no log line for the request: %q", h.logs.String())
	}
}

func TestToken(t *testing.T) {
	token := "0123456789abcdef-token"
	h := newHarness(t, token)
	for _, tc := range []struct {
		header string
		want   int
	}{
		{"", http.StatusUnauthorized},
		{"Bearer wrong-token-0123456789", http.StatusUnauthorized},
		{"Bearer " + token + "x", http.StatusUnauthorized},
		{"bearer " + token, http.StatusUnauthorized},
		{"Bearer " + token, http.StatusOK},
	} {
		header := http.Header{}
		if tc.header != "" {
			header.Set("Authorization", tc.header)
		}
		resp, _ := h.do(t, http.MethodGet, testLink, nil, header)
		if resp.StatusCode != tc.want {
			t.Errorf("Authorization %q: status %d, want %d", tc.header, resp.StatusCode, tc.want)
		}
		if tc.want == http.StatusUnauthorized && resp.Header.Get("WWW-Authenticate") == "" {
			t.Errorf("Authorization %q: no WWW-Authenticate", tc.header)
		}
	}
	if n := h.upstream.parseCalls.Load(); n != 1 {
		t.Errorf("upstream was asked %d times, want 1 (only the authorized request)", n)
	}
	resp, err := http.Get(h.srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("/healthz without a token: status %d, want 200", resp.StatusCode)
	}
}

func TestHealthz(t *testing.T) {
	h := newHarness(t, "")
	get := func() int {
		resp, err := http.Get(h.srv.URL + "/healthz")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if s := get(); s != http.StatusOK {
		t.Errorf("upstream ready: %d, want 200", s)
	}
	h.upstream.statusCode.Store(1)
	if s := get(); s != http.StatusServiceUnavailable {
		t.Errorf("upstream answering code 1: %d, want 503", s)
	}
	h.upstream.srv.Close()
	if s := get(); s != http.StatusServiceUnavailable {
		t.Errorf("upstream down: %d, want 503", s)
	}
}

func TestOtherMethodsAreRefused(t *testing.T) {
	h := newHarness(t, "")
	resp, err := http.Post(h.srv.URL+"/v1/stream?url="+url.QueryEscape(testLink), "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST: status %d, want 405", resp.StatusCode)
	}
	resp, err = http.Get(h.srv.URL + "/api/status")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("an upstream path: status %d, want 404", resp.StatusCode)
	}
}

func TestCallerLeavingCancelsTheCDNRequest(t *testing.T) {
	h := newHarness(t, "")
	h.upstream.setAnswer(func(string) any { return feed("", h.cdn.url("/slow"), "") })
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, h.srv.URL+"/v1/stream?url="+url.QueryEscape(testLink), nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(resp.Body, make([]byte, 1024)); err != nil {
		t.Fatal(err)
	}
	cancel()
	resp.Body.Close()
	select {
	case <-h.cdn.slowEnded:
	case <-time.After(5 * time.Second):
		t.Fatal("the CDN request was still open 5s after the caller left")
	}
}
