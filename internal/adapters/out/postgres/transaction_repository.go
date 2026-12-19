package postgres

import (
	"context"
	"database/sql"
	"errors"

	"github.com/guifami/pix-payments-api/internal/domain/transaction"
)

const paymentColumns = `id, payer_account_id, receiver_key, receiver_account_id, amount_cents, status,
	description, initiated_at, completed_at, failure_reason`

type TransactionRepository struct {
	db *DB
}

func NewTransactionRepository(db *DB) *TransactionRepository {
	return &TransactionRepository{db: db}
}

func (r *TransactionRepository) Create(ctx context.Context, payment *transaction.PixTransaction) error {
	_, err := r.db.conn(ctx).ExecContext(ctx,
		`INSERT INTO pix_transactions (`+paymentColumns+`) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		payment.ID, payment.PayerAccountID, payment.ReceiverKey, nullable(payment.ReceiverAccountID),
		payment.Amount.Cents(), string(payment.Status), payment.Description,
		payment.InitiatedAt, payment.CompletedAt, payment.FailureReason,
	)
	return err
}

func (r *TransactionRepository) FindByID(ctx context.Context, id string) (*transaction.PixTransaction, error) {
	return scanPayment(r.db.conn(ctx).QueryRowContext(ctx,
		`SELECT `+paymentColumns+` FROM pix_transactions WHERE id = $1`, id))
}

func (r *TransactionRepository) FindByIDForUpdate(ctx context.Context, id string) (*transaction.PixTransaction, error) {
	return scanPayment(r.db.conn(ctx).QueryRowContext(ctx,
		`SELECT `+paymentColumns+` FROM pix_transactions WHERE id = $1 FOR UPDATE`, id))
}

func (r *TransactionRepository) FindByPayerAccountID(ctx context.Context, accountID string) ([]transaction.PixTransaction, error) {
	return list(ctx, r.db, scanPayment,
		`SELECT `+paymentColumns+` FROM pix_transactions WHERE payer_account_id = $1 ORDER BY initiated_at DESC`, accountID)
}

func (r *TransactionRepository) Update(ctx context.Context, payment *transaction.PixTransaction) error {
	return r.db.execOne(ctx, transaction.ErrTransactionNotFound,
		`UPDATE pix_transactions SET receiver_account_id = $1, status = $2, completed_at = $3, failure_reason = $4
		 WHERE id = $5`,
		nullable(payment.ReceiverAccountID), string(payment.Status), payment.CompletedAt, payment.FailureReason, payment.ID,
	)
}

func nullable(value string) sql.NullString {
	return sql.NullString{String: value, Valid: value != ""}
}

func scanPayment(row scanner) (*transaction.PixTransaction, error) {
	var payment transaction.PixTransaction
	var receiver, description sql.NullString
	err := row.Scan(
		&payment.ID, &payment.PayerAccountID, &payment.ReceiverKey, &receiver, &payment.Amount, &payment.Status,
		&description, &payment.InitiatedAt, &payment.CompletedAt, &payment.FailureReason,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, transaction.ErrTransactionNotFound
	}
	if err != nil {
		return nil, err
	}
	payment.ReceiverAccountID, payment.Description = receiver.String, description.String
	return &payment, nil
}
