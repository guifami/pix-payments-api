package out

import (
	"context"

	"github.com/guifami/pix-payments-api/internal/domain/account"
)

type AccountRepository interface {
	// Create fails with account.ErrCPFAlreadyInUse when the CPF belongs to another account.
	Create(ctx context.Context, acc *account.Account) error
	FindByID(ctx context.Context, id string) (*account.Account, error)
	// FindByIDsForUpdate locks the accounts until the end of the transaction, always in the same
	// order, so that two opposite payments never wait for each other. Missing accounts are left out.
	FindByIDsForUpdate(ctx context.Context, ids ...string) (map[string]*account.Account, error)
	Update(ctx context.Context, acc *account.Account) error
}
