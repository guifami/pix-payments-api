package out

import (
	"context"

	"github.com/guifami/pix-payments-api/internal/domain/transaction"
)

type TransactionRepository interface {
	Create(ctx context.Context, tx *transaction.PixTransaction) error
	FindByID(ctx context.Context, id string) (*transaction.PixTransaction, error)
	// FindByIDForUpdate locks the payment until the end of the transaction.
	FindByIDForUpdate(ctx context.Context, id string) (*transaction.PixTransaction, error)
	FindByPayerAccountID(ctx context.Context, accountID string) ([]transaction.PixTransaction, error)
	Update(ctx context.Context, tx *transaction.PixTransaction) error
}
