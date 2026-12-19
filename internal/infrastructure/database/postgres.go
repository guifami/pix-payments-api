// Package database opens the connection pool.
package database

import (
	"context"
	"database/sql"
	"net"
	"net/url"
	"time"

	"github.com/guifami/pix-payments-api/internal/infrastructure/config"

	_ "github.com/lib/pq" // Registers the driver.
)

// Open returns a pool that already answered once.
func Open(ctx context.Context, cfg config.Config) (*sql.DB, error) {
	address := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(cfg.DBUser, cfg.DBPass),
		Host:     net.JoinHostPort(cfg.DBHost, cfg.DBPort),
		Path:     cfg.DBName,
		RawQuery: url.Values{"sslmode": {cfg.DBSSLMode}}.Encode(),
	}
	db, err := sql.Open("postgres", address.String())
	if err != nil {
		return nil, err
	}

	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(25)
	db.SetConnMaxLifetime(5 * time.Minute)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}
