package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

var ErrNotFound = errors.New("not found")
var ErrCodeExists = errors.New("code already exists")

type shortenRequest struct {
	URL string `json:"url"`
}

type shortenResponse struct {
	Code string `json:"code"`
}

type memoryEntry struct {
	url      string
	deadline time.Time
}

type memoryStore struct {
	mu   sync.RWMutex
	urls map[string]memoryEntry
}

type Store interface {
	Get(ctx context.Context, code string) (string, time.Time, error)
	Save(ctx context.Context, code string, longURL string, deadline time.Time) error
}

// new pattern?? assert at compile time that *memoryStore satisfies Store
var _ Store = (*memoryStore)(nil)

func (m *memoryStore) Get(_ context.Context, code string) (string, time.Time, error) {
	m.mu.RLock()
	e, ok := m.urls[code]
	m.mu.RUnlock()

	if !ok {
		return "", time.Time{}, ErrNotFound
	}
	return e.url, e.deadline, nil
}

func (m *memoryStore) Save(_ context.Context, code string, longURL string, deadline time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, exists := m.urls[code]
	if !exists {
		m.urls[code] = memoryEntry{url: longURL, deadline: deadline}
		return nil
	}

	return ErrCodeExists
}

func NewMemoryStore() *memoryStore {
	return &memoryStore{urls: make(map[string]memoryEntry)}
}

type server struct {
	store Store
	cache Cache
}

const maxAttempts = 5
const linkLifetime = 24 * time.Hour

func (s *server) handleShorten(w http.ResponseWriter, r *http.Request) {
	var req shortenRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid json body", http.StatusBadRequest)
		return
	}

	u, err := url.ParseRequestURI(req.URL)
	if err != nil {
		http.Error(w, "invalid url", http.StatusBadRequest)
		return
	}

	if !(u.Scheme == "http" || u.Scheme == "https") {
		http.Error(w, "invalid scheme", http.StatusBadRequest)
		return
	}

	if u.Host == "" {
		http.Error(w, "invalid hostname", http.StatusBadRequest)
		return
	}

	var code string

	for range maxAttempts {
		candidate, err := generateCode(7)
		if err != nil {
			log.Printf("shorten: generate code: %v", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}

		storedErr := s.store.Save(r.Context(), candidate, req.URL, time.Now().Add(linkLifetime))

		if storedErr == nil {
			code = candidate
			break
		}
		if errors.Is(storedErr, ErrCodeExists) {
			continue
		}
		log.Printf("shorten: store code: %v", storedErr)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	if code == "" {
		log.Printf("failed to generate non-colliding code")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	body, err := json.Marshal(shortenResponse{Code: code})
	if err != nil {
		log.Printf("shorten: marshal error: %v", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if _, err := w.Write(body); err != nil {
		log.Printf("shorten: write response: %v", err)
	}
}

func (s *server) handleRedirect(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")

	cached, err := s.cache.Get(r.Context(), code)
	if err == nil {
		http.Redirect(w, r, cached, http.StatusFound)
		return
	}

	if errors.Is(err, ErrLinkExpired) {
		http.Error(w, "link expired", http.StatusGone)
		return
	}

	longUrl, deadline, err := s.store.Get(r.Context(), code)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		log.Printf("redirect: get: %v", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	if time.Now().After(deadline) {
		http.Error(w, "link expired", http.StatusGone)
		return
	}

	s.cache.Set(r.Context(), code, longUrl, deadline)
	http.Redirect(w, r, longUrl, http.StatusFound)
}

func generateCode(n int) (string, error) {
	alph := "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

	var code strings.Builder
	for range n {
		r, err := rand.Int(rand.Reader, big.NewInt(int64(len(alph))))
		if err != nil {
			return "", err
		}
		code.WriteString(string(alph[r.Int64()]))
	}
	return code.String(), nil
}

func run() (err error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	path := "shortener.db"
	store, err := NewSQLStore(path)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}

	defer func() {
		if cerr := store.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("error closing database: %w", cerr)
		}
	}()

	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if _, err := fmt.Fprint(w, "health ok"); err != nil {
			log.Printf("health: write response: %v\n", err)
		}
	})

	s := &server{store: store, cache: newMemoryCache(5 * time.Minute)}

	mux.HandleFunc("POST /shorten", s.handleShorten)
	mux.HandleFunc("GET /{code}", s.handleRedirect)

	srv := &http.Server{Addr: ":8080", Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	log.Println("Listening on :8080")

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if serr := srv.Shutdown(shutdownCtx); serr != nil {
			return fmt.Errorf("server shutdown: %w", serr)
		}
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
