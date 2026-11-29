package main

import (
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

type cache struct {
	urlMap map[string]entry
	mu     sync.RWMutex
	ttl    time.Duration
}

func (c *cache) Set(code string, link string, linkDeadline time.Time, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()

	entries := entry{
		url: link, linkDeadline: linkDeadline, cacheDeadline: now.Add(c.ttl),
	}

	c.urlMap[code] = entries
}

func (c *cache) Get(code string, now time.Time) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	got, ok := c.urlMap[code]

	if !ok {
		return "", ErrNotFound
	}

	if now.After(got.linkDeadline) {
		delete(c.urlMap, code)
		return "", ErrLinkExpired
	}

	if now.After(got.cacheDeadline) {
		delete(c.urlMap, code)
		return "", ErrNotFound
	}

	return got.url, nil
}

func newCache(ttl time.Duration) *cache {
	return &cache{ttl: ttl, urlMap: make(map[string]entry)}
}
