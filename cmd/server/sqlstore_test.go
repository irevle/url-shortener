package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func newTestStore(t *testing.T) *sqlStore {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "test.db")
	store, err := NewSQLStore(path)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	t.Cleanup(func() {
		if err := store.pool.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})
	return store
}

func TestSQLStoreSaveAndGet(t *testing.T) {
	store := newTestStore(t)
	code := "qWeR890"
	longURL := "https://soundflare.com"
	deadline := time.Now().Add(time.Hour)
	err := store.Save(t.Context(), code, longURL, deadline)
	if err != nil {
		t.Fatalf("save code: %v", err)
	}

	result, gotDeadline, err := store.Get(t.Context(), code)
	if err != nil {
		t.Fatalf("get code: %v", err)
	}

	if result != longURL {
		t.Errorf("result %q, want %q", result, longURL)
	}

	if gotDeadline.Unix() != deadline.Unix() {
		t.Errorf("deadline %v, want %v", gotDeadline, deadline)
	}
}

func TestSQLStoreDuplicate(t *testing.T) {
	store := newTestStore(t)
	code := "qWeR890"
	longURL := "https://soundflare.com"
	deadline := time.Now().Add(time.Hour)
	err := store.Save(t.Context(), code, longURL, deadline)
	if err != nil {
		t.Fatalf("save code: %v", err)
	}
	err = store.Save(t.Context(), code, longURL, deadline)
	if !errors.Is(err, ErrCodeExists) {
		t.Errorf("second save: got %v, want %v", err, ErrCodeExists)
	}
}

func TestSQLStoreGetMissing(t *testing.T) {
	store := newTestStore(t)
	code := "qWeR890"
	longURL := "https://soundflare.com"
	err := store.Save(t.Context(), code, longURL, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("save code: %v", err)
	}

	_, _, err = store.Get(t.Context(), "abc123")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("get missing code: got %v, want %v", err, ErrNotFound)
	}
}

func TestSQLStoreBreak(t *testing.T) {
	store := newTestStore(t)
	err := store.Close()
	if err != nil {
		t.Errorf("close store: %v", err)
	}
	code := "qWeR890"
	longURL := "https://soundflare.com"

	err = store.Save(t.Context(), code, longURL, time.Now().Add(time.Hour))
	if err == nil {
		t.Errorf("save while closed: got nil, want an error")
	}
	if errors.Is(err, ErrCodeExists) {
		t.Errorf("save while closed: got %v, must not be %v", err, ErrCodeExists)
	}

	_, _, err = store.Get(t.Context(), code)
	if err == nil {
		t.Errorf("get while closed: got nil, want an error")
	}

	if errors.Is(err, ErrNotFound) {
		t.Errorf("get while closed: got %v, must not be %v", err, ErrNotFound)
	}
}

func TestSQLStoreGetCancelled(t *testing.T) {
	store := newTestStore(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	code := "qWeR890"

	_, _, err := store.Get(ctx, code)

	if err == nil {
		t.Errorf("get is cancelled: got nil, want an error")
		return
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("get is cancelled: got %v, want %v", err, context.Canceled)
	}
}

func TestSQLStoreSaveCancelled(t *testing.T) {
	store := newTestStore(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	code := "qWeR890"
	longURL := "https://soundflare.com"

	err := store.Save(ctx, code, longURL, time.Now().Add(time.Hour))

	if err == nil {
		t.Errorf("save is cancelled: got nil, want an error")
		return
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("save is cancelled: got %v, want %v", err, context.Canceled)
	}
}

func TestSQLStoreConcurrency(t *testing.T) {
	store := newTestStore(t)
	wg := sync.WaitGroup{}
	for i := range 30 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code := fmt.Sprintf("code%d", i)
			link := fmt.Sprintf("https://example.com/%d", i)
			err := store.Save(t.Context(), code, link, time.Now().Add(time.Hour))

			if err != nil {
				t.Errorf("save code%d: %v", i, err)
			}

		}()
	}

	wg.Wait()

	for i := range 30 {
		link := fmt.Sprintf("https://example.com/%d", i)
		got, _, err := store.Get(t.Context(), fmt.Sprintf("code%d", i))

		if err != nil {
			t.Fatalf("get code%d: %v", i, err)
		}

		if got != link {
			t.Errorf("fetch url: got %v, want %v", got, link)
		}
	}
}
