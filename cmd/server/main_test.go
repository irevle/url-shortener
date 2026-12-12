package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func (m *memoryStore) count() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.urls)
}

func BenchmarkMarshal(b *testing.B) {
	res := shortenResponse{Code: "ABCDEFG"}
	for b.Loop() {
		_, _ = json.Marshal(res)
	}
}

func BenchmarkEncode(b *testing.B) {
	res := shortenResponse{Code: "ABCDEFG"}
	for b.Loop() {
		_ = json.NewEncoder(io.Discard).Encode(res)
	}
}

func TestGenerateCode(t *testing.T) {
	const alph = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

	code, err := generateCode(7)
	// check err is nil
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// check len(code) == 7
	if len(code) != 7 {
		t.Errorf("got length %d, want 7", len(code))
	}
	// check every character is in the alphabet
	for _, c := range code {
		if !strings.ContainsRune(alph, c) {
			t.Errorf("char '%q' is not an alphabet", c)
		}
	}
}

func TestHandleShorten(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		wantStatus int
	}{
		{"valid url", `{"url":"https://example.com"}`, http.StatusCreated},
		{"bad json", `not json`, http.StatusBadRequest},
		{"banana", `{"url":"banana"}`, http.StatusBadRequest},
		{"ftp scheme", `{"url":"ftp://example2.com"}`, http.StatusBadRequest},
		{"empty url", `{"url":""}`, http.StatusBadRequest},
		{"no host", `{"url":"http://"}`, http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := NewMemoryStore()
			s := &server{store: store, cache: newMemoryCache(5 * time.Minute)}

			mux := http.NewServeMux()

			mux.HandleFunc("POST /shorten", s.handleShorten)

			req := httptest.NewRequest(http.MethodPost, "/shorten", strings.NewReader(tt.body))
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Errorf("got status %d, want %d", rec.Code, tt.wantStatus)
			}

			count := store.count()
			if tt.wantStatus != http.StatusCreated {
				if count != 0 {
					t.Errorf("stored %v urls for a rejected request, want 0", count)
				}
				return
			}

			if !(count == 1) {
				t.Errorf("stored %v urls, want 1", count)
			}

			var resp shortenResponse
			if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
				t.Fatalf("decode response: %v", err)
			}

			if len(resp.Code) != 7 {
				t.Errorf("code length is %v, want 7", len(resp.Code))
			}

			gotURL, _, err := s.store.Get(t.Context(), resp.Code)
			if err != nil {
				t.Fatalf("get stored url: %v", err)
			}

			if gotURL != "https://example.com" {
				t.Errorf("stored url = %q, want %q", gotURL, "https://example.com")
			}

			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Errorf("content-type = %q, want application/json", ct)
			}

		})
	}
}

func TestRedirect(t *testing.T) {
	code := "asd123"
	longURL := "https://cloudflare.com"
	tests := []struct {
		name         string
		path         string
		wantStatus   int
		wantLocation string
		lifetime     time.Duration
	}{
		{"hit", "/" + code, http.StatusFound, longURL, time.Hour},
		{"miss", "/asd124", http.StatusNotFound, "", time.Hour},
		{"wrong casing", "/Asd123", http.StatusNotFound, "", time.Hour},
		{"expired", "/asd123", http.StatusGone, "", -time.Hour},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &server{store: NewMemoryStore(), cache: newMemoryCache(5 * time.Minute)}
			storeErr := s.store.Save(t.Context(), code, longURL, time.Now().Add(tt.lifetime))

			if storeErr != nil {
				t.Fatalf("failed saving item to store: %v", storeErr)
			}

			mux := http.NewServeMux()

			mux.HandleFunc("GET /{code}", s.handleRedirect)

			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			rec := httptest.NewRecorder()

			// act
			mux.ServeHTTP(rec, req)

			// assert
			if rec.Code != tt.wantStatus {
				t.Errorf("got status %v, want %v", rec.Code, tt.wantStatus)
			}

			if loc := rec.Header().Get("Location"); loc != tt.wantLocation {
				t.Errorf("location = %q, want %q", loc, tt.wantLocation)
			}
		})
	}
}

type fakeStore struct {
	calls      int
	collisions int
	result     error
}

var _ Store = (*fakeStore)(nil)

func (f *fakeStore) Get(_ context.Context, code string) (string, time.Time, error) {
	return "", time.Time{}, ErrNotFound
}

func (f *fakeStore) Save(_ context.Context, code string, longURL string, deadline time.Time) error {
	f.calls++
	if f.calls <= f.collisions {
		return ErrCodeExists
	}
	return f.result
}

func TestHandleShortenFakeStore(t *testing.T) {
	tests := []struct {
		name       string
		collisions int
		result     error
		wantStatus int
		wantCalls  int
	}{
		{"store breaks", 0, errors.New("placeholder"), http.StatusInternalServerError, 1},
		{"retry-success", 2, nil, http.StatusCreated, 3},
		{"collides", maxAttempts + 1, nil, http.StatusInternalServerError, maxAttempts},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeStore{
				collisions: tt.collisions,
				result:     tt.result,
			}
			s := &server{store: fake, cache: newMemoryCache(5 * time.Minute)}

			mux := http.NewServeMux()

			mux.HandleFunc("POST /shorten", s.handleShorten)

			req := httptest.NewRequest(http.MethodPost, "/shorten", strings.NewReader(`{"url":"https://example.com"}`))
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Errorf("got status %d, want %d", rec.Code, tt.wantStatus)
			}

			if fake.calls != tt.wantCalls {
				t.Errorf("call counter got %v, want %v", fake.calls, tt.wantCalls)
			}

			if tt.result != nil {
				if strings.Contains(rec.Body.String(), tt.result.Error()) {
					t.Errorf("response leaked internal error: %q", rec.Body.String())
				}
			}

			if tt.wantStatus != http.StatusCreated {
				return
			}

			var resp shortenResponse
			if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
				t.Fatalf("decode response: %v", err)
			}

			if len(resp.Code) != 7 {
				t.Errorf("code length is %v, want 7", len(resp.Code))
			}
		})
	}
}

type countingStore struct {
	*memoryStore
	gets int
}

func (c *countingStore) Get(ctx context.Context, code string) (string, time.Time, error) {
	c.gets++
	return c.memoryStore.Get(ctx, code)
}

func TestRedirectUsesCache(t *testing.T) {
	code := "asd123"
	longURL := "https://cloudflare.com"
	c := &countingStore{memoryStore: NewMemoryStore()}
	storeErr := c.memoryStore.Save(t.Context(), code, longURL, time.Now().Add(time.Hour))

	if storeErr != nil {
		t.Fatalf("failed saving item to store: %v", storeErr)
	}

	s := &server{store: c, cache: newMemoryCache(5 * time.Minute)}
	mux := http.NewServeMux()

	mux.HandleFunc("GET /{code}", s.handleRedirect)

	req := httptest.NewRequest(http.MethodGet, "/"+code, nil)
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusFound {
		t.Errorf("got status %v, want %v", rec.Code, http.StatusFound)
	}

	if loc := rec.Header().Get("Location"); loc != longURL {
		t.Errorf("location = %q, want %q", loc, longURL)
	}

	req = httptest.NewRequest(http.MethodGet, "/"+code, nil)
	rec = httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusFound {
		t.Errorf("got status %v, want %v", rec.Code, http.StatusFound)
	}

	if loc := rec.Header().Get("Location"); loc != longURL {
		t.Errorf("location = %q, want %q", loc, longURL)
	}

	if c.gets != 1 {
		t.Errorf("Store Get called %d times, want 1", c.gets)
	}
}
