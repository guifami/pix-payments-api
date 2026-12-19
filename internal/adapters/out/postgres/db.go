// Package postgres stores accounts, keys, payments and the events waiting to be sent.
package postgres

import (
	"context"
	"database/sql"
	"errors"

	"github.com/lib/pq"
)

// querier is what the connection pool and a transaction have in common.
type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// scanner is a single row, from either QueryRow or Query.
type scanner interface {
	Scan(dest ...any) error
}

type transactionKey struct{}

// DB implements portout.Transactor. The open transaction travels in the context, so the
// repositories take part in it without knowing who started it.
type DB struct {
	pool *sql.DB
}

func NewDB(pool *sql.DB) *DB {
	return &DB{pool: pool}
}

func (d *DB) WithinTransaction(ctx context.Context, fn func(ctx context.Context) error) error {
	tx, err := d.pool.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // Does nothing after a commit.

	if err := fn(context.WithValue(ctx, transactionKey{}, tx)); err != nil {
		return err
	}
	return tx.Commit()
}

func (d *DB) conn(ctx context.Context) querier {
	if tx, ok := ctx.Value(transactionKey{}).(*sql.Tx); ok {
		return tx
	}
	return d.pool
}

// execOne runs a statement that must change a row, and returns missing when there is none.
func (d *DB) execOne(ctx context.Context, missing error, query string, args ...any) error {
	result, err := d.conn(ctx).ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if rows, err := result.RowsAffected(); err != nil || rows == 0 {
		return errors.Join(err, missing)
	}
	return nil
}

// list reads every row of a query.
func list[T any](ctx context.Context, d *DB, scan func(scanner) (*T, error), query string, args ...any) ([]T, error) {
	rows, err := d.conn(ctx).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []T
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func isUniqueViolation(err error) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && pqErr.Code == "23505"
}
