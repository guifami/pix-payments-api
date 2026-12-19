// Package usecase holds the operations of the system, written only in terms of the ports.
package usecase

import (
	"context"

	portin "github.com/guifami/pix-payments-api/internal/application/ports/in"
	portout "github.com/guifami/pix-payments-api/internal/application/ports/out"
	"github.com/guifami/pix-payments-api/internal/domain/account"
	"github.com/guifami/pix-payments-api/internal/logger"

	"go.uber.org/zap"
)

type AccountService struct {
	db       portout.Transactor
	accounts portout.AccountRepository
}

func NewAccountService(db portout.Transactor, accounts portout.AccountRepository) portin.AccountUseCase {
	return &AccountService{db: db, accounts: accounts}
}

func (s *AccountService) Create(ctx context.Context, ownerName, cpf string) (*account.Account, error) {
	acc, err := account.NewAccount(ownerName, cpf)
	if err != nil {
		return nil, err
	}
	if err := s.accounts.Create(ctx, acc); err != nil {
		return nil, err
	}

	logger.FromContext(ctx).Info("account created", zap.String("account_id", acc.ID))
	return acc, nil
}

func (s *AccountService) GetByID(ctx context.Context, id string) (*account.Account, error) {
	return s.accounts.FindByID(ctx, id)
}

func (s *AccountService) GetBalance(ctx context.Context, id string) (account.Money, error) {
	acc, err := s.accounts.FindByID(ctx, id)
	if err != nil {
		return 0, err
	}
	return acc.Balance, nil
}

// Deposit locks the account, so that a payment at the same moment is not overwritten.
func (s *AccountService) Deposit(ctx context.Context, id string, amountCents int64) (*account.Account, error) {
	amount := account.Money(amountCents)
	if !amount.IsPositive() {
		return nil, account.ErrInvalidAmount
	}

	var acc *account.Account
	err := s.db.WithinTransaction(ctx, func(ctx context.Context) error {
		locked, err := s.accounts.FindByIDsForUpdate(ctx, id)
		if err != nil {
			return err
		}
		acc = locked[id]
		if acc == nil {
			return account.ErrAccountNotFound
		}
		if err := acc.Credit(amount); err != nil {
			return err
		}
		return s.accounts.Update(ctx, acc)
	})
	if err != nil {
		return nil, err
	}

	logger.FromContext(ctx).Info("deposit completed",
		zap.String("account_id", id), zap.Int64("amount_cents", amountCents))
	return acc, nil
}
