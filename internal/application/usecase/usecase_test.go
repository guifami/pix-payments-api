package usecase_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	portin "github.com/guifami/pix-payments-api/internal/application/ports/in"
	"github.com/guifami/pix-payments-api/internal/application/usecase"
	"github.com/guifami/pix-payments-api/internal/domain/account"
	"github.com/guifami/pix-payments-api/internal/domain/pixkey"
	"github.com/guifami/pix-payments-api/internal/domain/transaction"
	"github.com/guifami/pix-payments-api/internal/testsupport"
)

const (
	anaCPF   = "11144477735"
	mariaCPF = "52998224725"
	mariaKey = "maria@example.com"
)

var errDatabase = errors.New("database is down")

type fixture struct {
	store    *testsupport.Store
	accounts portin.AccountUseCase
	keys     portin.PixKeyUseCase
	payments portin.PaymentUseCase
	ana      string // Has R$ 500.00.
	maria    string // Has nothing, and owns mariaKey.
}

func setup(t *testing.T) *fixture {
	t.Helper()
	store := testsupport.NewStore()
	accounts, keys, payments := store.AccountRepository(), store.KeyRepository(), store.PaymentRepository()
	f := &fixture{
		store:    store,
		accounts: usecase.NewAccountService(store, accounts),
		keys:     usecase.NewPixKeyService(store, keys, accounts),
		payments: usecase.NewPaymentService(store, payments, accounts, keys, store),
	}

	ctx := context.Background()
	ana, err := f.accounts.Create(ctx, "Ana", anaCPF)
	must(t, err)
	maria, err := f.accounts.Create(ctx, "Maria", mariaCPF)
	must(t, err)
	_, err = f.accounts.Deposit(ctx, ana.ID, 50000)
	must(t, err)
	_, err = f.keys.Register(ctx, maria.ID, "EMAIL", mariaKey)
	must(t, err)
	f.ana, f.maria = ana.ID, maria.ID
	return f
}

func (f *fixture) deactivate(id string) {
	acc := f.store.Accounts[id]
	acc.Deactivate()
	f.store.Accounts[id] = acc
}

func (f *fixture) balances() [2]int64 {
	return [2]int64{f.store.Accounts[f.ana].Balance.Cents(), f.store.Accounts[f.maria].Balance.Cents()}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func wantError(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("error = %v, want %v", got, want)
	}
}

func TestAccounts(t *testing.T) {
	ctx := context.Background()

	t.Run("creates, finds and tells the balance", func(t *testing.T) {
		f := setup(t)
		acc, err := f.accounts.GetByID(ctx, f.ana)
		must(t, err)
		if acc.OwnerName != "Ana" || acc.CPF != anaCPF {
			t.Errorf("account = %+v", acc)
		}
		balance, err := f.accounts.GetBalance(ctx, f.ana)
		must(t, err)
		if balance != 50000 {
			t.Errorf("balance = %d, want 50000", balance)
		}
	})

	t.Run("refuses an invalid or repeated CPF", func(t *testing.T) {
		f := setup(t)
		_, err := f.accounts.Create(ctx, "Ana", "123")
		wantError(t, err, account.ErrInvalidCPF)
		_, err = f.accounts.Create(ctx, "Other", anaCPF)
		wantError(t, err, account.ErrCPFAlreadyInUse)
	})

	t.Run("refuses an unknown account", func(t *testing.T) {
		f := setup(t)
		_, err := f.accounts.GetBalance(ctx, "nobody")
		wantError(t, err, account.ErrAccountNotFound)
		_, err = f.accounts.Deposit(ctx, "nobody", 100)
		wantError(t, err, account.ErrAccountNotFound)
	})

	t.Run("refuses a deposit that cannot be made", func(t *testing.T) {
		f := setup(t)
		for _, cents := range []int64{0, -1} {
			_, err := f.accounts.Deposit(ctx, f.ana, cents)
			wantError(t, err, account.ErrInvalidAmount)
		}

		f.store.Fail["accounts.FindByIDsForUpdate"] = errDatabase
		_, err := f.accounts.Deposit(ctx, f.ana, 100)
		wantError(t, err, errDatabase)
		delete(f.store.Fail, "accounts.FindByIDsForUpdate")

		f.deactivate(f.ana)
		_, err = f.accounts.Deposit(ctx, f.ana, 100)
		wantError(t, err, account.ErrAccountInactive)
	})
}

func TestPixKeys(t *testing.T) {
	ctx := context.Background()

	t.Run("finds, lists and deletes", func(t *testing.T) {
		f := setup(t)
		key, err := f.keys.GetByValue(ctx, mariaKey)
		must(t, err)
		if key.AccountID != f.maria {
			t.Errorf("owner = %s, want %s", key.AccountID, f.maria)
		}
		must(t, f.keys.Delete(ctx, mariaKey, f.maria))
		keys, err := f.keys.ListByAccount(ctx, f.maria)
		must(t, err)
		if len(keys) != 0 {
			t.Errorf("keys = %v, want none", keys)
		}
	})

	t.Run("only the owner deletes", func(t *testing.T) {
		f := setup(t)
		wantError(t, f.keys.Delete(ctx, mariaKey, f.ana), pixkey.ErrUnauthorized)
		wantError(t, f.keys.Delete(ctx, "nobody@example.com", f.ana), pixkey.ErrKeyNotFound)
		f.store.Fail["keys.Delete"] = errDatabase
		wantError(t, f.keys.Delete(ctx, mariaKey, f.maria), errDatabase)
	})

	t.Run("accepts five keys for each account", func(t *testing.T) {
		f := setup(t)
		for i := 1; i < pixkey.MaxPerAccount; i++ {
			_, err := f.keys.Register(ctx, f.maria, "EMAIL", fmt.Sprintf("maria%d@example.com", i))
			must(t, err)
		}
		_, err := f.keys.Register(ctx, f.maria, "CPF", mariaCPF)
		wantError(t, err, pixkey.ErrKeyLimitReached)
	})

	for name, test := range map[string]struct {
		prepare func(f *fixture)
		owner   string
		value   string
		want    error
	}{
		"invalid value":   {value: "not an e-mail", want: pixkey.ErrInvalidKeyValue},
		"repeated key":    {value: mariaKey, want: pixkey.ErrKeyAlreadyExists},
		"unknown account": {owner: "nobody", value: "new@example.com", want: account.ErrAccountNotFound},
		"inactive account": {
			prepare: func(f *fixture) { f.deactivate(f.ana) }, value: "new@example.com", want: account.ErrAccountInactive,
		},
		"database down on the account": {
			prepare: func(f *fixture) { f.store.Fail["accounts.FindByIDsForUpdate"] = errDatabase },
			value:   "new@example.com", want: errDatabase,
		},
		"database down on the count": {
			prepare: func(f *fixture) { f.store.Fail["keys.CountByAccountID"] = errDatabase },
			value:   "new@example.com", want: errDatabase,
		},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			f := setup(t)
			if test.prepare != nil {
				test.prepare(f)
			}
			owner := test.owner
			if owner == "" {
				owner = f.ana
			}
			_, err := f.keys.Register(ctx, owner, "EMAIL", test.value)
			wantError(t, err, test.want)
		})
	}
}

func TestInitiatePayment(t *testing.T) {
	ctx := context.Background()

	t.Run("stores the payment and its event without moving money", func(t *testing.T) {
		f := setup(t)
		payment, err := f.payments.Initiate(ctx, f.ana, mariaKey, " lunch ", 10000)
		must(t, err)
		if payment.Status != transaction.Pending || payment.Description != "lunch" {
			t.Errorf("payment = %+v", payment)
		}
		if len(f.store.Events) != 1 || f.store.Events[0] != transaction.Pending {
			t.Errorf("events = %v, want one PENDING", f.store.Events)
		}
		if f.balances() != [2]int64{50000, 0} {
			t.Errorf("balances = %v", f.balances())
		}
		listed, err := f.payments.ListByAccount(ctx, f.ana)
		must(t, err)
		if len(listed) != 1 || listed[0].ID != payment.ID {
			t.Errorf("listed = %v", listed)
		}
	})

	t.Run("keeps no payment when its event cannot be stored", func(t *testing.T) {
		f := setup(t)
		f.store.Fail["events.Publish"] = errDatabase
		_, err := f.payments.Initiate(ctx, f.ana, mariaKey, "", 100)
		wantError(t, err, errDatabase)
		if len(f.store.Payments) != 0 {
			t.Errorf("payments = %v, want none", f.store.Payments)
		}
	})

	for name, test := range map[string]struct {
		prepare func(f *fixture)
		payer   string
		key     string
		cents   int64
		want    error
	}{
		"amount of zero":     {cents: 0, want: transaction.ErrInvalidAmount},
		"unknown payer":      {payer: "nobody", cents: 100, want: account.ErrAccountNotFound},
		"unknown key":        {key: "nobody@example.com", cents: 100, want: pixkey.ErrKeyNotFound},
		"insufficient funds": {cents: 50001, want: account.ErrInsufficientFunds},
		"inactive payer": {
			prepare: func(f *fixture) { f.deactivate(f.ana) }, cents: 100, want: account.ErrAccountInactive,
		},
		"own key": {
			prepare: func(f *fixture) { _, _ = f.keys.Register(ctx, f.ana, "CPF", anaCPF) },
			key:     anaCPF, cents: 100, want: transaction.ErrSameAccount,
		},
		"database down": {
			prepare: func(f *fixture) { f.store.Fail["payments.Create"] = errDatabase }, cents: 100, want: errDatabase,
		},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			f := setup(t)
			if test.prepare != nil {
				test.prepare(f)
			}
			payer, key := test.payer, test.key
			if payer == "" {
				payer = f.ana
			}
			if key == "" {
				key = mariaKey
			}
			_, err := f.payments.Initiate(ctx, payer, key, "", test.cents)
			wantError(t, err, test.want)
		})
	}
}

func TestProcessPayment(t *testing.T) {
	ctx := context.Background()

	initiate := func(t *testing.T) (*fixture, string) {
		f := setup(t)
		payment, err := f.payments.Initiate(ctx, f.ana, mariaKey, "", 10000)
		must(t, err)
		return f, payment.ID
	}

	t.Run("moves the money once", func(t *testing.T) {
		f, id := initiate(t)
		must(t, f.payments.Process(ctx, id))
		wantError(t, f.payments.Process(ctx, id), transaction.ErrTransactionAlreadyProcessed)

		payment, err := f.payments.GetByID(ctx, id)
		must(t, err)
		if payment.Status != transaction.Completed || payment.ReceiverAccountID != f.maria {
			t.Errorf("payment = %+v", payment)
		}
		if f.balances() != [2]int64{40000, 10000} {
			t.Errorf("balances = %v, want [40000 10000]", f.balances())
		}
		if len(f.store.Events) != 2 || f.store.Events[1] != transaction.Completed {
			t.Errorf("events = %v", f.store.Events)
		}
	})

	t.Run("does not know the payment", func(t *testing.T) {
		f := setup(t)
		wantError(t, f.payments.Process(ctx, "nothing"), transaction.ErrTransactionNotFound)
	})

	for name, test := range map[string]struct {
		change func(f *fixture)
		reason error
	}{
		"the money is gone": {reason: account.ErrInsufficientFunds, change: func(f *fixture) {
			acc := f.store.Accounts[f.ana]
			acc.Balance = 0
			f.store.Accounts[f.ana] = acc
		}},
		"the key was deleted":     {reason: pixkey.ErrKeyNotFound, change: func(f *fixture) { delete(f.store.Keys, mariaKey) }},
		"the receiver is gone":    {reason: account.ErrAccountNotFound, change: func(f *fixture) { delete(f.store.Accounts, f.maria) }},
		"the receiver is blocked": {reason: account.ErrAccountInactive, change: func(f *fixture) { f.deactivate(f.maria) }},
		"the key moved to the payer": {reason: transaction.ErrSameAccount, change: func(f *fixture) {
			key := f.store.Keys[mariaKey]
			key.AccountID = f.ana
			f.store.Keys[mariaKey] = key
		}},
	} {
		t.Run("ends as failed when "+name, func(t *testing.T) {
			f, id := initiate(t)
			test.change(f)
			before := f.balances()
			must(t, f.payments.Process(ctx, id))

			payment := f.store.Payments[id]
			if payment.Status != transaction.Failed || *payment.FailureReason != test.reason.Error() {
				t.Errorf("payment = %+v", payment)
			}
			if f.balances() != before {
				t.Errorf("balances = %v, want %v", f.balances(), before)
			}
			if f.store.Events[1] != transaction.Failed {
				t.Errorf("events = %v", f.store.Events)
			}
		})
	}

	for _, operation := range []string{
		"keys.FindByValue", "accounts.FindByIDsForUpdate", "accounts.Update ana", "accounts.Update maria",
		"payments.Update", "events.Publish",
	} {
		t.Run("changes nothing when the database fails on "+operation, func(t *testing.T) {
			f, id := initiate(t)
			name := map[string]string{"accounts.Update ana": "accounts.Update " + f.ana, "accounts.Update maria": "accounts.Update " + f.maria}[operation]
			if name == "" {
				name = operation
			}
			f.store.Fail[name] = errDatabase
			wantError(t, f.payments.Process(ctx, id), errDatabase)
			if f.balances() != [2]int64{50000, 0} || f.store.Payments[id].Status != transaction.Pending {
				t.Fatalf("balances = %v, status = %s", f.balances(), f.store.Payments[id].Status)
			}

			delete(f.store.Fail, name)
			must(t, f.payments.Process(ctx, id))
			if f.balances() != [2]int64{40000, 10000} {
				t.Errorf("balances after the retry = %v", f.balances())
			}
		})
	}
}
