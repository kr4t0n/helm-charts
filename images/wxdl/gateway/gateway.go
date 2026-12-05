package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"time"
)

// shareLink is upstream's own pattern for the links its parse_sph route takes.
var shareLink = regexp.MustCompile(`^https://weixin\.qq\.com/sph/([A-Za-z0-9_-]+)/?$`)

const (
	resolveTimeout = 30 * time.Second
	maxCacheItems  = 256
	maxMessageLen  = 200
)

// Response headers passed from the CDN to the caller. Others, such as cookies
// or caching rules for the signed URL, stay behind.
var passHeaders = []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified", "ETag"}

type gateway struct {
	cfg          config
	log          *slog.Logger
	upstreamBase string
	upstream     *http.Client
	cdn          *http.Client
	cache        *linkCache
}

func newCDNTransport() http.RoundTripper {
	return &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		IdleConnTimeout:       90 * time.Second,
		ForceAttemptHTTP2:     true,
		// Byte ranges must refer to the file as stored, so never ask for gzip.
		DisableCompression: true,
	}
}

func newGateway(cfg config, logger *slog.Logger, upstreamBase string, cdnTransport http.RoundTripper) *gateway {
	g := &gateway{
		cfg:          cfg,
		log:          logger,
		upstreamBase: upstreamBase,
		upstream:     &http.Client{Transport: &http.Transport{Proxy: nil}},
		cache:        newLinkCache(cfg.cacheTTL, maxCacheItems, time.Now),
	}
	g.cdn = &http.Client{
		Transport: cdnTransport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			return g.checkCDNURL(req.URL)
		},
	}
	return g
}

func (g *gateway) routes() http.Handler {
	mux := http.NewServeMux()
	// A GET pattern also serves HEAD.
	mux.HandleFunc("GET /healthz", g.healthz)
	mux.HandleFunc("GET /v1/stream", g.authorize(g.stream))
	return mux
}

func (g *gateway) authorize(next http.HandlerFunc) http.HandlerFunc {
	if g.cfg.token == "" {
		return next
	}
	want := sha256.Sum256([]byte("Bearer " + g.cfg.token))
	return func(w http.ResponseWriter, r *http.Request) {
		got := sha256.Sum256([]byte(r.Header.Get("Authorization")))
		if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="wxdl"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func (g *gateway) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.upstreamBase+"/api/status", nil)
	if err != nil {
		http.Error(w, "upstream unavailable", http.StatusServiceUnavailable)
		return
	}
	resp, err := g.upstream.Do(req)
	if err != nil {
		http.Error(w, "upstream unavailable", http.StatusServiceUnavailable)
		return
	}
	defer resp.Body.Close()
	var status struct {
		Code int `json:"code"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&status) != nil || status.Code != 0 {
		http.Error(w, "upstream not ready", http.StatusServiceUnavailable)
		return
	}
	io.WriteString(w, "ok\n")
}

func (g *gateway) stream(w http.ResponseWriter, r *http.Request) {
	m := shareLink.FindStringSubmatch(r.URL.Query().Get("url"))
	if m == nil {
		http.Error(w, "url must be a https://weixin.qq.com/sph/<id> link", http.StatusBadRequest)
		return
	}
	id := m[1]
	codec := r.URL.Query().Get("codec")
	if codec != "" && codec != "h264" && codec != "h265" {
		http.Error(w, "codec must be h264 or h265", http.StatusBadRequest)
		return
	}

	start := time.Now()
	status, n, err := g.serveVideo(w, r, id, codec)
	attrs := []any{"id", id, "codec", codec, "method", r.Method, "status", status, "bytes", n, "duration", time.Since(start).Round(time.Millisecond)}
	if err != nil {
		attrs = append(attrs, "err", err.Error())
	}
	g.log.Info("stream", attrs...)
}

func (g *gateway) serveVideo(w http.ResponseWriter, r *http.Request, id, codec string) (int, int64, error) {
	link := "https://weixin.qq.com/sph/" + id
	urls, cached, err := g.cache.get(r.Context(), link, g.resolve)
	if err != nil {
		return fail(w, http.StatusBadGateway, fmt.Errorf("resolve: %w", err))
	}
	resp, err := g.fetch(r, urls.pick(codec))
	// A signed URL from the cache may have expired: resolve the link once more.
	if err == nil && cached && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) {
		resp.Body.Close()
		g.cache.drop(link)
		if urls, _, err = g.cache.get(r.Context(), link, g.resolve); err != nil {
			return fail(w, http.StatusBadGateway, fmt.Errorf("resolve: %w", err))
		}
		resp, err = g.fetch(r, urls.pick(codec))
	}
	if err != nil {
		return fail(w, http.StatusBadGateway, fmt.Errorf("fetch: %w", err))
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK, http.StatusPartialContent, http.StatusRequestedRangeNotSatisfiable:
	default:
		return fail(w, http.StatusBadGateway, fmt.Errorf("fetch: the CDN answered %d", resp.StatusCode))
	}
	for _, h := range passHeaders {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s.mp4"`, id))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(resp.StatusCode)
	if r.Method == http.MethodHead {
		return resp.StatusCode, 0, nil
	}
	n, err := io.Copy(w, resp.Body)
	return resp.StatusCode, n, err
}

func fail(w http.ResponseWriter, status int, err error) (int, int64, error) {
	http.Error(w, err.Error(), status)
	return status, 0, err
}

// fetch requests target from the CDN with the caller's method and byte range.
// Errors leave out the URL, since its query carries signed tokens.
func (g *gateway) fetch(r *http.Request, target string) (*http.Response, error) {
	u, err := url.Parse(target)
	if err != nil {
		return nil, errors.New("the video URL does not parse")
	}
	if err := g.checkCDNURL(u); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, u.String(), nil)
	if err != nil {
		return nil, errors.New("the video URL does not parse")
	}
	for _, h := range []string{"Range", "If-Range"} {
		if v := r.Header.Get(h); v != "" {
			req.Header.Set(h, v)
		}
	}
	resp, err := g.cdn.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, err
	}
	return resp, nil
}

func (g *gateway) checkCDNURL(u *url.URL) error {
	if u.Scheme != "https" || u.User != nil || !slices.Contains(g.cfg.allowedHosts, u.Host) {
		return fmt.Errorf("the video URL is not on an allowed host (https, %v)", g.cfg.allowedHosts)
	}
	return nil
}

// parseAnswer is the part of upstream's parse_sph answer the gateway reads:
// upstream's {code, msg, data} wrapper around the Channels feed info.
type parseAnswer struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data struct {
		Data struct {
			FeedInfo struct {
				VideoURL string `json:"videoUrl"`
				H264     struct {
					VideoURL string `json:"videoUrl"`
				} `json:"h264VideoInfo"`
				H265 struct {
					VideoURL string `json:"videoUrl"`
				} `json:"h265VideoInfo"`
			} `json:"feedInfo"`
		} `json:"data"`
	} `json:"data"`
}

type videoURLs struct {
	h264, h265 string
}

func (v videoURLs) pick(codec string) string {
	if codec == "h265" && v.h265 != "" {
		return v.h265
	}
	return v.h264
}

func (g *gateway) resolve(ctx context.Context, link string) (videoURLs, error) {
	ctx, cancel := context.WithTimeout(ctx, resolveTimeout)
	defer cancel()
	q := url.Values{"url": {link}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.upstreamBase+"/api/channels/parse_sph?"+q.Encode(), nil)
	if err != nil {
		return videoURLs{}, err
	}
	resp, err := g.upstream.Do(req)
	if err != nil {
		return videoURLs{}, errors.New("upstream is not answering")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return videoURLs{}, fmt.Errorf("upstream answered %d", resp.StatusCode)
	}
	var ans parseAnswer
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&ans); err != nil {
		return videoURLs{}, errors.New("upstream's answer is not JSON")
	}
	if ans.Code != 0 {
		return videoURLs{}, fmt.Errorf("upstream: %s", truncate(ans.Msg, maxMessageLen))
	}
	feed := ans.Data.Data.FeedInfo
	urls := videoURLs{h264: feed.H264.VideoURL, h265: feed.H265.VideoURL}
	if urls.h264 == "" {
		urls.h264 = feed.VideoURL
	}
	if urls.h264 == "" {
		return videoURLs{}, errors.New("upstream's answer holds no video URL")
	}
	for _, s := range []string{urls.h264, urls.h265} {
		if s == "" {
			continue
		}
		u, err := url.Parse(s)
		if err != nil {
			return videoURLs{}, errors.New("upstream's video URL does not parse")
		}
		if err := g.checkCDNURL(u); err != nil {
			return videoURLs{}, err
		}
	}
	return urls, nil
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
