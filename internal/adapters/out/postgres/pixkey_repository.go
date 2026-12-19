package postgres

import (
	"context"
	"database/sql"
	"errors"

	"github.com/guifami/pix-payments-api/internal/domain/pixkey"
)

const keyColumns = `id, account_id, key_type, key_value, status, created_at`

type PixKeyRepository struct {
	db *DB
}

func NewPixKeyRepository(db *DB) *PixKeyRepository {
	return &PixKeyRepository{db: db}
}

func (r *PixKeyRepository) Create(ctx context.Context, key *pixkey.PixKey) error {
	_, err := r.db.conn(ctx).ExecContext(ctx,
		`INSERT INTO pix_keys (`+keyColumns+`) VALUES ($1, $2, $3, $4, $5, $6)`,
		key.ID, key.AccountID, string(key.Type), key.Value, string(key.Status), key.CreatedAt,
	)
	if isUniqueViolation(err) {
		return pixkey.ErrKeyAlreadyExists
	}
	return err
}

func (r *PixKeyRepository) FindByValue(ctx context.Context, keyValue string) (*pixkey.PixKey, error) {
	return scanKey(r.db.conn(ctx).QueryRowContext(ctx,
		`SELECT `+keyColumns+` FROM pix_keys WHERE key_value = $1`, keyValue))
}

func (r *PixKeyRepository) FindByAccountID(ctx context.Context, accountID string) ([]pixkey.PixKey, error) {
	return list(ctx, r.db, scanKey,
		`SELECT `+keyColumns+` FROM pix_keys WHERE account_id = $1 ORDER BY created_at`, accountID)
}

func (r *PixKeyRepository) CountByAccountID(ctx context.Context, accountID string) (int, error) {
	var count int
	err := r.db.conn(ctx).QueryRowContext(ctx,
		`SELECT COUNT(*) FROM pix_keys WHERE account_id = $1`, accountID).Scan(&count)
	return count, err
}

func (r *PixKeyRepository) Delete(ctx context.Context, keyValue string) error {
	return r.db.execOne(ctx, pixkey.ErrKeyNotFound, `DELETE FROM pix_keys WHERE key_value = $1`, keyValue)
}

func scanKey(row scanner) (*pixkey.PixKey, error) {
	var key pixkey.PixKey
	err := row.Scan(&key.ID, &key.AccountID, &key.Type, &key.Value, &key.Status, &key.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, pixkey.ErrKeyNotFound
	}
	if err != nil {
		return nil, err
	}
	return &key, nil
}
