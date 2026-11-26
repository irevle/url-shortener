package main

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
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
	err := store.Save(t.Context(), code, longURL)
	if err != nil {
		t.Fatalf("save code: %v", err)
	}

	result, err := store.Get(t.Context(), code)
	if err != nil {
		t.Fatalf("get code: %v", err)
	}

	if result != longURL {
		t.Errorf("result %q, want %q", result, longURL)
	}
}

func TestSQLStoreDuplicate(t *testing.T) {
	store := newTestStore(t)
	code := "qWeR890"
	longURL := "https://soundflare.com"
	err := store.Save(t.Context(), code, longURL)
	if err != nil {
		t.Fatalf("save code: %v", err)
	}
	err = store.Save(t.Context(), code, longURL)
	if !errors.Is(err, ErrCodeExists) {
		t.Errorf("second save: got %v, want %v", err, ErrCodeExists)
	}
}

func TestSQLStoreGetMissing(t *testing.T) {
	store := newTestStore(t)
	code := "qWeR890"
	longURL := "https://soundflare.com"
	err := store.Save(t.Context(), code, longURL)
	if err != nil {
		t.Fatalf("save code: %v", err)
	}

	_, err = store.Get(t.Context(), "abc123")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("get missing code: got %v, want %v", err, ErrNotFound)
	}
}

func TestSQLStoreBreak(t *testing.T) {
	store := newTestStore(t)
	err := store.Close()
	code := "qWeR890"
	longURL := "https://soundflare.com"

	err = store.Save(t.Context(), code, longURL)
	if err == nil {
		t.Errorf("save while closed: got nil, want an error")
	}
	if errors.Is(err, ErrNotFound) {
		t.Errorf("save while closed: got %v, want %v", err, ErrNotFound)
	}

	_, err = store.Get(t.Context(), code)
	if err == nil {
		t.Errorf("save while closed: got nil, want an error")
	}
	if errors.Is(err, ErrCodeExists) {
		t.Errorf("get while closed: got %v, want %v", err, ErrCodeExists)
	}
}

func TestSQLStoreGetCancelled(t *testing.T) {
	store := newTestStore(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	code := "qWeR890"

	_, err := store.Get(ctx, code)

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

	err := store.Save(ctx, code, longURL)

	if err == nil {
		t.Errorf("save is cancelled: got nil, want an error")
		return
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("save is cancelled: got %v, want %v", err, context.Canceled)
	}
}
