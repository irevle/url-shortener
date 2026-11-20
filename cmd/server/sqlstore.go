package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	sqlite "modernc.org/sqlite"
	sqlitelib "modernc.org/sqlite/lib"
)

type sqlStore struct {
	pool *sql.DB
}

var _ Store = (*sqlStore)(nil)

func (s *sqlStore) Get(code string) (string, error) {
	ctx := context.Background()
	var longURL string
	err := s.pool.QueryRowContext(ctx, `SELECT long_url FROM urls WHERE code = ?`, code).Scan(&longURL)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("get code: %w", err)
	}
	return longURL, nil
}

func (s *sqlStore) Save(code string, longURL string) error {
	ctx := context.Background()
	_, err := s.pool.ExecContext(ctx, `INSERT INTO urls (code, long_url) VALUES (?, ?)`,
		code,
		longURL)
	if err != nil {
		var se *sqlite.Error
		if errors.As(err, &se) {
			if se.Code() == sqlitelib.SQLITE_CONSTRAINT_PRIMARYKEY {
				return ErrCodeExists
			}
		}
		return fmt.Errorf("save code: %w", err)
	}
	return nil
}

func (s *sqlStore) Close() error {
	return s.pool.Close()
}

func NewSQLStore(path string) (*sqlStore, error) {
	pool, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	err = pool.Ping()
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}

	query := `CREATE TABLE IF NOT EXISTS urls (
    code       TEXT PRIMARY KEY,
    long_url   TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
	);`

	_, err = pool.Exec(query)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("create table: %w", err)
	}

	return &sqlStore{pool: pool}, nil
}
