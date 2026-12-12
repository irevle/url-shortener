package main

import (
	"context"
	"errors"
	"sync"
	"time"
)

var ErrLinkExpired = errors.New("link has expired")

type entry struct {
	url           string
	linkDeadline  time.Time
	cacheDeadline time.Time
}

type memoryCache struct {
	urlMap map[string]entry
	mu     sync.RWMutex
	ttl    time.Duration
	now    func() time.Time
}

type Cache interface {
	Get(ctx context.Context, code string) (string, error)
	Set(ctx context.Context, code, url string, deadline time.Time)
}

var _ Cache = (*memoryCache)(nil)

func (c *memoryCache) Set(_ context.Context, code, url string, deadline time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()

	cn := c.now()
	entries := entry{
		url: url, linkDeadline: deadline, cacheDeadline: cn.Add(c.ttl),
	}

	c.urlMap[code] = entries
}

func (c *memoryCache) Get(_ context.Context, code string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	cn := c.now()
	got, ok := c.urlMap[code]

	if !ok {
		return "", ErrNotFound
	}

	if cn.After(got.linkDeadline) {
		delete(c.urlMap, code)
		return "", ErrLinkExpired
	}

	if cn.After(got.cacheDeadline) {
		delete(c.urlMap, code)
		return "", ErrNotFound
	}

	return got.url, nil
}

func newMemoryCache(ttl time.Duration) *memoryCache {
	return &memoryCache{ttl: ttl, urlMap: make(map[string]entry), now: time.Now}
}
