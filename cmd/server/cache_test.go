package main

import (
	"errors"
	"testing"
	"time"
)

func TestCacheGet(t *testing.T) {
	start := time.Now()
	code := "abc123"
	link := "https://example.com"
	tests := []struct {
		name    string
		setup   bool
		after   time.Duration
		wantURL string
		wantErr error
	}{
		{"hit", true, (1 * time.Minute), link, nil},
		{"stale", true, (10 * time.Minute), "", ErrNotFound},
		{"no copy", false, (0 * time.Minute), "", ErrNotFound},
		{"expired link", true, (2 * time.Hour), "", ErrLinkExpired},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newMemoryCache(5 * time.Minute)
			c.now = func() time.Time { return start }
			if tt.setup {
				c.Set(t.Context(), code, link, start.Add(1*time.Hour))
			}

			c.now = func() time.Time { return start.Add(tt.after) }
			got, err := c.Get(t.Context(), code)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("get cache: got %v, want %v", err, tt.wantErr)
			}

			if got != tt.wantURL {
				t.Errorf("link cache: got %q, want %q", got, tt.wantURL)
			}
		})
	}
}
