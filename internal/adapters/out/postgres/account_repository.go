package postgres

import (
	"context"
	"database/sql"
	"errors"

	"github.com/guifami/pix-payments-api/internal/domain/account"

	"github.com/lib/pq"
)

const accountColumns = `id, owner_name, cpf, balance_cents, status, created_at, updated_at`

type AccountRepository struct {
	db *DB
}

func NewAccountRepository(db *DB) *AccountRepository {
	return &AccountRepository{db: db}
}

func (r *AccountRepository) Create(ctx context.Context, acc *account.Account) error {
	_, err := r.db.conn(ctx).ExecContext(ctx,
		`INSERT INTO accounts (`+accountColumns+`) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		acc.ID, acc.OwnerName, acc.CPF.String(), acc.Balance.Cents(), string(acc.Status), acc.CreatedAt, acc.UpdatedAt,
	)
	if isUniqueViolation(err) {
		return account.ErrCPFAlreadyInUse
	}
	return err
}

func (r *AccountRepository) FindByID(ctx context.Context, id string) (*account.Account, error) {
	return scanAccount(r.db.conn(ctx).QueryRowContext(ctx,
		`SELECT `+accountColumns+` FROM accounts WHERE id = $1`, id))
}

func (r *AccountRepository) FindByIDsForUpdate(ctx context.Context, ids ...string) (map[string]*account.Account, error) {
	rows, err := list(ctx, r.db, scanAccount,
		`SELECT `+accountColumns+` FROM accounts WHERE id = ANY($1) ORDER BY id FOR UPDATE`, pq.Array(ids))
	if err != nil {
		return nil, err
	}

	accounts := make(map[string]*account.Account, len(rows))
	for i := range rows {
		accounts[rows[i].ID] = &rows[i]
	}
	return accounts, nil
}

func (r *AccountRepository) Update(ctx context.Context, acc *account.Account) error {
	return r.db.execOne(ctx, account.ErrAccountNotFound,
		`UPDATE accounts SET balance_cents = $1, status = $2, updated_at = $3 WHERE id = $4`,
		acc.Balance.Cents(), string(acc.Status), acc.UpdatedAt, acc.ID,
	)
}

func scanAccount(row scanner) (*account.Account, error) {
	var acc account.Account
	err := row.Scan(&acc.ID, &acc.OwnerName, &acc.CPF, &acc.Balance, &acc.Status, &acc.CreatedAt, &acc.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, account.ErrAccountNotFound
	}
	if err != nil {
		return nil, err
	}
	return &acc, nil
}
