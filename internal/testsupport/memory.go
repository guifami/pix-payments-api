// Package testsupport has an in-memory implementation of the output ports, used only by tests.
package testsupport

import (
	"context"
	"maps"
	"slices"

	"github.com/guifami/pix-payments-api/internal/domain/account"
	"github.com/guifami/pix-payments-api/internal/domain/pixkey"
	"github.com/guifami/pix-payments-api/internal/domain/transaction"
)

// Store keeps copies, like a database: changing an entity has no effect until it is updated.
type Store struct {
	Accounts map[string]account.Account
	Keys     map[string]pixkey.PixKey
	Payments map[string]transaction.PixTransaction
	Events   []transaction.TransactionStatus

	// Fail makes an operation return an error, such as Fail["accounts.Update"].
	Fail map[string]error
}

func NewStore() *Store {
	return &Store{
		Accounts: map[string]account.Account{},
		Keys:     map[string]pixkey.PixKey{},
		Payments: map[string]transaction.PixTransaction{},
		Fail:     map[string]error{},
	}
}

func (s *Store) AccountRepository() Accounts { return Accounts{s} }
func (s *Store) KeyRepository() Keys         { return Keys{s} }
func (s *Store) PaymentRepository() Payments { return Payments{s} }

// WithinTransaction undoes every change when fn fails.
func (s *Store) WithinTransaction(ctx context.Context, fn func(ctx context.Context) error) error {
	accounts, keys, payments, events := maps.Clone(s.Accounts), maps.Clone(s.Keys), maps.Clone(s.Payments), slices.Clone(s.Events)
	if err := fn(ctx); err != nil {
		s.Accounts, s.Keys, s.Payments, s.Events = accounts, keys, payments, events
		return err
	}
	return nil
}

func (s *Store) Publish(_ context.Context, payment *transaction.PixTransaction) error {
	if err := s.Fail["events.Publish"]; err != nil {
		return err
	}
	s.Events = append(s.Events, payment.Status)
	return nil
}

type Accounts struct{ s *Store }

func (r Accounts) Create(_ context.Context, acc *account.Account) error {
	for _, other := range r.s.Accounts {
		if other.CPF == acc.CPF {
			return account.ErrCPFAlreadyInUse
		}
	}
	r.s.Accounts[acc.ID] = *acc
	return r.s.Fail["accounts.Create"]
}

func (r Accounts) FindByID(_ context.Context, id string) (*account.Account, error) {
	if err := r.s.Fail["accounts.FindByID"]; err != nil {
		return nil, err
	}
	acc, ok := r.s.Accounts[id]
	if !ok {
		return nil, account.ErrAccountNotFound
	}
	return &acc, nil
}

func (r Accounts) FindByIDsForUpdate(_ context.Context, ids ...string) (map[string]*account.Account, error) {
	found := map[string]*account.Account{}
	for _, id := range ids {
		if acc, ok := r.s.Accounts[id]; ok {
			found[id] = &acc
		}
	}
	return found, r.s.Fail["accounts.FindByIDsForUpdate"]
}

func (r Accounts) Update(_ context.Context, acc *account.Account) error {
	if err := r.s.Fail["accounts.Update "+acc.ID]; err != nil {
		return err
	}
	r.s.Accounts[acc.ID] = *acc
	return nil
}

type Keys struct{ s *Store }

func (r Keys) Create(_ context.Context, key *pixkey.PixKey) error {
	if _, taken := r.s.Keys[key.Value]; taken {
		return pixkey.ErrKeyAlreadyExists
	}
	r.s.Keys[key.Value] = *key
	return nil
}

func (r Keys) FindByValue(_ context.Context, value string) (*pixkey.PixKey, error) {
	if err := r.s.Fail["keys.FindByValue"]; err != nil {
		return nil, err
	}
	key, ok := r.s.Keys[value]
	if !ok {
		return nil, pixkey.ErrKeyNotFound
	}
	return &key, nil
}

func (r Keys) FindByAccountID(_ context.Context, accountID string) ([]pixkey.PixKey, error) {
	var keys []pixkey.PixKey
	for _, key := range r.s.Keys {
		if key.BelongsTo(accountID) {
			keys = append(keys, key)
		}
	}
	return keys, r.s.Fail["keys.FindByAccountID"]
}

func (r Keys) CountByAccountID(ctx context.Context, accountID string) (int, error) {
	keys, _ := r.FindByAccountID(ctx, accountID)
	return len(keys), r.s.Fail["keys.CountByAccountID"]
}

func (r Keys) Delete(_ context.Context, value string) error {
	if err := r.s.Fail["keys.Delete"]; err != nil {
		return err
	}
	delete(r.s.Keys, value)
	return nil
}

type Payments struct{ s *Store }

func (r Payments) Create(_ context.Context, payment *transaction.PixTransaction) error {
	r.s.Payments[payment.ID] = *payment
	return r.s.Fail["payments.Create"]
}

func (r Payments) FindByID(_ context.Context, id string) (*transaction.PixTransaction, error) {
	payment, ok := r.s.Payments[id]
	if !ok {
		return nil, transaction.ErrTransactionNotFound
	}
	return &payment, nil
}

func (r Payments) FindByIDForUpdate(ctx context.Context, id string) (*transaction.PixTransaction, error) {
	return r.FindByID(ctx, id)
}

func (r Payments) FindByPayerAccountID(_ context.Context, accountID string) ([]transaction.PixTransaction, error) {
	var payments []transaction.PixTransaction
	for _, payment := range r.s.Payments {
		if payment.PayerAccountID == accountID {
			payments = append(payments, payment)
		}
	}
	return payments, r.s.Fail["payments.FindByPayerAccountID"]
}

func (r Payments) Update(_ context.Context, payment *transaction.PixTransaction) error {
	if err := r.s.Fail["payments.Update"]; err != nil {
		return err
	}
	r.s.Payments[payment.ID] = *payment
	return nil
}
