package usecase

import (
	"context"
	"errors"

	portin "github.com/guifami/pix-payments-api/internal/application/ports/in"
	portout "github.com/guifami/pix-payments-api/internal/application/ports/out"
	"github.com/guifami/pix-payments-api/internal/domain/account"
	"github.com/guifami/pix-payments-api/internal/domain/pixkey"
	"github.com/guifami/pix-payments-api/internal/domain/transaction"
	"github.com/guifami/pix-payments-api/internal/logger"

	"go.uber.org/zap"
)

type PaymentService struct {
	db       portout.Transactor
	payments portout.TransactionRepository
	accounts portout.AccountRepository
	keys     portout.PixKeyRepository
	events   portout.EventPublisher
}

func NewPaymentService(
	db portout.Transactor,
	payments portout.TransactionRepository,
	accounts portout.AccountRepository,
	keys portout.PixKeyRepository,
	events portout.EventPublisher,
) portin.PaymentUseCase {
	return &PaymentService{db: db, payments: payments, accounts: accounts, keys: keys, events: events}
}

// Initiate checks the payment and stores it together with the event that starts the transfer.
func (s *PaymentService) Initiate(ctx context.Context, payerAccountID, receiverKey, description string, amountCents int64) (*transaction.PixTransaction, error) {
	payment, err := transaction.NewTransaction(payerAccountID, receiverKey, description, account.Money(amountCents))
	if err != nil {
		return nil, err
	}

	payer, err := s.accounts.FindByID(ctx, payerAccountID)
	if err != nil {
		return nil, err
	}
	if !payer.IsActive() {
		return nil, account.ErrAccountInactive
	}

	key, err := s.keys.FindByValue(ctx, receiverKey)
	if err != nil {
		return nil, err
	}
	if key.BelongsTo(payer.ID) {
		return nil, transaction.ErrSameAccount
	}

	// Only an early answer to the client: the balance is checked again, under a lock, in Process.
	if payer.Balance < payment.Amount {
		return nil, account.ErrInsufficientFunds
	}

	err = s.db.WithinTransaction(ctx, func(ctx context.Context) error {
		if err := s.payments.Create(ctx, payment); err != nil {
			return err
		}
		return s.events.Publish(ctx, payment)
	})
	if err != nil {
		return nil, err
	}

	logger.FromContext(ctx).Info("payment initiated", zap.String("transaction_id", payment.ID))
	return payment, nil
}

// Process moves the money. Debit, credit, status and event are stored together or not at all.
//
// A payment refused by a business rule ends as FAILED and is not an error. An error means that
// nothing was stored, so the caller can try again.
func (s *PaymentService) Process(ctx context.Context, transactionID string) error {
	var payment *transaction.PixTransaction
	err := s.db.WithinTransaction(ctx, func(ctx context.Context) error {
		var err error
		if payment, err = s.payments.FindByIDForUpdate(ctx, transactionID); err != nil {
			return err
		}
		if err := payment.StartProcessing(); err != nil {
			return err
		}

		if err := s.transfer(ctx, payment); err != nil {
			if !isRefusal(err) {
				return err
			}
			if err := payment.Fail(err.Error()); err != nil {
				return err
			}
		}

		if err := s.payments.Update(ctx, payment); err != nil {
			return err
		}
		return s.events.Publish(ctx, payment)
	})
	if err != nil {
		return err
	}

	logger.FromContext(ctx).Info("payment processed", zap.String("status", string(payment.Status)))
	return nil
}

func (s *PaymentService) transfer(ctx context.Context, payment *transaction.PixTransaction) error {
	key, err := s.keys.FindByValue(ctx, payment.ReceiverKey)
	if err != nil {
		return err
	}
	// The key may have moved to another account since the payment was initiated.
	if key.BelongsTo(payment.PayerAccountID) {
		return transaction.ErrSameAccount
	}

	locked, err := s.accounts.FindByIDsForUpdate(ctx, payment.PayerAccountID, key.AccountID)
	if err != nil {
		return err
	}
	payer, receiver := locked[payment.PayerAccountID], locked[key.AccountID]
	if payer == nil || receiver == nil {
		return account.ErrAccountNotFound
	}

	if err := payer.Debit(payment.Amount); err != nil {
		return err
	}
	if err := receiver.Credit(payment.Amount); err != nil {
		return err
	}
	if err := s.accounts.Update(ctx, payer); err != nil {
		return err
	}
	if err := s.accounts.Update(ctx, receiver); err != nil {
		return err
	}
	return payment.Complete(receiver.ID)
}

// isRefusal tells a business rule, which ends the payment, from a technical failure.
func isRefusal(err error) bool {
	for _, refusal := range []error{
		pixkey.ErrKeyNotFound,
		account.ErrAccountNotFound,
		account.ErrAccountInactive,
		account.ErrInsufficientFunds,
		transaction.ErrSameAccount,
	} {
		if errors.Is(err, refusal) {
			return true
		}
	}
	return false
}

func (s *PaymentService) GetByID(ctx context.Context, id string) (*transaction.PixTransaction, error) {
	return s.payments.FindByID(ctx, id)
}

func (s *PaymentService) ListByAccount(ctx context.Context, accountID string) ([]transaction.PixTransaction, error) {
	return s.payments.FindByPayerAccountID(ctx, accountID)
}
