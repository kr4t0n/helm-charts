package main

import (
	"context"
	"sync"
	"time"
)

// linkCache keeps each share link's resolved video URLs for a while, and lets
// concurrent requests for one link share a single resolution. A player opens
// several range requests per video, and each resolution is a call to Yuanbao
// on the user's account.
type linkCache struct {
	ttl time.Duration
	max int
	now func() time.Time

	mu       sync.Mutex
	entries  map[string]cacheEntry
	inflight map[string]*resolveCall
}

type cacheEntry struct {
	urls    videoURLs
	expires time.Time
}

type resolveCall struct {
	done chan struct{}
	urls videoURLs
	err  error
}

type resolveFunc func(context.Context, string) (videoURLs, error)

func newLinkCache(ttl time.Duration, max int, now func() time.Time) *linkCache {
	return &linkCache{
		ttl:      ttl,
		max:      max,
		now:      now,
		entries:  map[string]cacheEntry{},
		inflight: map[string]*resolveCall{},
	}
}

// get returns the link's URLs and whether they came from the cache. The
// resolution outlives a caller that goes away, since others may wait on it.
func (c *linkCache) get(ctx context.Context, link string, resolve resolveFunc) (videoURLs, bool, error) {
	c.mu.Lock()
	if e, ok := c.entries[link]; ok && c.now().Before(e.expires) {
		c.mu.Unlock()
		return e.urls, true, nil
	}
	call, ok := c.inflight[link]
	if !ok {
		call = &resolveCall{done: make(chan struct{})}
		c.inflight[link] = call
		c.mu.Unlock()

		call.urls, call.err = resolve(context.WithoutCancel(ctx), link)

		c.mu.Lock()
		delete(c.inflight, link)
		if call.err == nil {
			c.store(link, call.urls)
		}
		c.mu.Unlock()
		close(call.done)
		return call.urls, false, call.err
	}
	c.mu.Unlock()

	select {
	case <-call.done:
		return call.urls, false, call.err
	case <-ctx.Done():
		return videoURLs{}, false, ctx.Err()
	}
}

func (c *linkCache) drop(link string) {
	c.mu.Lock()
	delete(c.entries, link)
	c.mu.Unlock()
}

// store needs c.mu held.
func (c *linkCache) store(link string, urls videoURLs) {
	now := c.now()
	for k, e := range c.entries {
		if !now.Before(e.expires) {
			delete(c.entries, k)
		}
	}
	for len(c.entries) >= c.max {
		var oldest string
		var oldestExp time.Time
		for k, e := range c.entries {
			if oldest == "" || e.expires.Before(oldestExp) {
				oldest, oldestExp = k, e.expires
			}
		}
		delete(c.entries, oldest)
	}
	c.entries[link] = cacheEntry{urls: urls, expires: now.Add(c.ttl)}
}
