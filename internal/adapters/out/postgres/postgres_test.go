package postgres_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/guifami/pix-payments-api/internal/adapters/events"
	"github.com/guifami/pix-payments-api/internal/adapters/out/postgres"
	portin "github.com/guifami/pix-payments-api/internal/application/ports/in"
	"github.com/guifami/pix-payments-api/internal/application/usecase"
	"github.com/guifami/pix-payments-api/internal/domain/account"
	"github.com/guifami/pix-payments-api/internal/domain/pixkey"
	"github.com/guifami/pix-payments-api/internal/domain/transaction"

	_ "github.com/lib/pq"
	"github.com/testcontainers/testcontainers-go"
	pgcontainer "github.com/testcontainers/testcontainers-go/modules/postgres"
)

// pool points to a real PostgreSQL with the migrations of the project.
var pool *sql.DB

func TestMain(m *testing.M) {
	ctx := context.Background()
	migrations, err := filepath.Glob("../../../../migrations/*.up.sql")
	if err != nil || len(migrations) == 0 {
		log.Fatalf("migrations not found: %v", err)
	}
	container, err := pgcontainer.Run(ctx, "postgres:16-alpine",
		pgcontainer.WithOrderedInitScripts(migrations...), pgcontainer.BasicWaitStrategies())
	if err != nil {
		log.Fatalf("these tests need Docker: %v", err)
	}
	address, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		log.Fatal(err)
	}
	if pool, err = sql.Open("postgres", address); err != nil {
		log.Fatal(err)
	}
	pool.SetMaxOpenConns(20)

	code := m.Run()
	_ = pool.Close()
	_ = testcontainers.TerminateContainer(container)
	os.Exit(code)
}

type fixture struct {
	accounts portin.AccountUseCase
	keys     portin.PixKeyUseCase
	payments portin.PaymentUseCase
	outbox   *postgres.Outbox
	ana      *account.Account
	maria    *account.Account
}

func setup(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	_, err := pool.ExecContext(ctx, `TRUNCATE accounts, pix_keys, pix_transactions, outbox_events`)
	must(t, err)

	db := postgres.NewDB(pool)
	accounts, keys, outbox := postgres.NewAccountRepository(db), postgres.NewPixKeyRepository(db), postgres.NewOutbox(db)
	f := &fixture{
		accounts: usecase.NewAccountService(db, accounts),
		keys:     usecase.NewPixKeyService(db, keys, accounts),
		payments: usecase.NewPaymentService(db, postgres.NewTransactionRepository(db), accounts, keys, outbox),
		outbox:   outbox,
	}
	f.ana, err = f.accounts.Create(ctx, "Ana", "11144477735")
	must(t, err)
	f.maria, err = f.accounts.Create(ctx, "Maria", "52998224725")
	must(t, err)
	_, err = f.keys.Register(ctx, f.ana.ID, "EMAIL", "ana@example.com")
	must(t, err)
	_, err = f.keys.Register(ctx, f.maria.ID, "EMAIL", "maria@example.com")
	must(t, err)
	return f
}

func (f *fixture) balance(t *testing.T, acc *account.Account) int64 {
	t.Helper()
	balance, err := f.accounts.GetBalance(context.Background(), acc.ID)
	must(t, err)
	return balance.Cents()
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

// parallel runs fn many times at once and returns the errors.
func parallel(times int, fn func(i int) error) []error {
	failures := make([]error, times)
	var wg sync.WaitGroup
	for i := range times {
		wg.Go(func() { failures[i] = fn(i) })
	}
	wg.Wait()
	return failures
}

func TestPaymentFromStartToEnd(t *testing.T) {
	f, ctx := setup(t), context.Background()
	_, err := f.accounts.Deposit(ctx, f.ana.ID, 10000)
	must(t, err)
	payment, err := f.payments.Initiate(ctx, f.ana.ID, "maria@example.com", "lunch", 2500)
	must(t, err)
	must(t, f.payments.Process(ctx, payment.ID))

	stored, err := f.payments.GetByID(ctx, payment.ID)
	must(t, err)
	if stored.Status != transaction.Completed || stored.ReceiverAccountID != f.maria.ID || stored.Description != "lunch" || stored.CompletedAt == nil {
		t.Errorf("payment = %+v", stored)
	}
	listed, err := f.payments.ListByAccount(ctx, f.ana.ID)
	must(t, err)
	if len(listed) != 1 {
		t.Errorf("listed %d payments, want 1", len(listed))
	}
	if ana, maria := f.balance(t, f.ana), f.balance(t, f.maria); ana != 7500 || maria != 2500 {
		t.Errorf("balances = %d and %d, want 7500 and 2500", ana, maria)
	}
}

// The balance covers 10 of the 40 payments. Each one must see what the others spent.
func TestPaymentsAtTheSameTimeNeverSpendTwice(t *testing.T) {
	f, ctx := setup(t), context.Background()
	_, err := f.accounts.Deposit(ctx, f.ana.ID, 10000)
	must(t, err)

	ids := make([]string, 40)
	for i := range ids {
		payment, err := f.payments.Initiate(ctx, f.ana.ID, "maria@example.com", "", 1000)
		must(t, err)
		ids[i] = payment.ID
	}
	for _, err := range parallel(len(ids), func(i int) error { return f.payments.Process(ctx, ids[i]) }) {
		must(t, err)
	}

	if ana, maria := f.balance(t, f.ana), f.balance(t, f.maria); ana != 0 || maria != 10000 {
		t.Errorf("balances = %d and %d, want 0 and 10000", ana, maria)
	}
	completed := 0
	for _, id := range ids {
		payment, err := f.payments.GetByID(ctx, id)
		must(t, err)
		if payment.Status == transaction.Completed {
			completed++
		}
	}
	if completed != 10 {
		t.Errorf("%d payments completed, want 10", completed)
	}
}

// Opposite payments lock the same two accounts. Without a fixed order they would wait forever.
func TestOppositePaymentsDoNotBlockEachOther(t *testing.T) {
	f := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, acc := range []*account.Account{f.ana, f.maria} {
		_, err := f.accounts.Deposit(ctx, acc.ID, 50000)
		must(t, err)
	}

	for _, err := range parallel(60, func(i int) error {
		payer, key := f.ana.ID, "maria@example.com"
		if i%2 == 1 {
			payer, key = f.maria.ID, "ana@example.com"
		}
		payment, err := f.payments.Initiate(ctx, payer, key, "", 100)
		if err != nil {
			return err
		}
		return f.payments.Process(ctx, payment.ID)
	}) {
		must(t, err)
	}
	if ana, maria := f.balance(t, f.ana), f.balance(t, f.maria); ana != 50000 || maria != 50000 {
		t.Errorf("balances = %d and %d, want 50000 each", ana, maria)
	}
}

func TestDepositsAtTheSameTimeAreAllKept(t *testing.T) {
	f, ctx := setup(t), context.Background()
	for _, err := range parallel(30, func(int) error { _, err := f.accounts.Deposit(ctx, f.ana.ID, 10); return err }) {
		must(t, err)
	}
	if got := f.balance(t, f.ana); got != 300 {
		t.Errorf("balance = %d, want 300", got)
	}
}

func TestTheSamePaymentIsProcessedOnce(t *testing.T) {
	f, ctx := setup(t), context.Background()
	_, err := f.accounts.Deposit(ctx, f.ana.ID, 10000)
	must(t, err)
	payment, err := f.payments.Initiate(ctx, f.ana.ID, "maria@example.com", "", 1000)
	must(t, err)

	processed := 0
	for _, err := range parallel(10, func(int) error { return f.payments.Process(ctx, payment.ID) }) {
		if err == nil {
			processed++
			continue
		}
		wantError(t, err, transaction.ErrTransactionAlreadyProcessed)
	}
	if processed != 1 || f.balance(t, f.maria) != 1000 {
		t.Errorf("processed %d times, receiver has %d", processed, f.balance(t, f.maria))
	}
}

func TestKeys(t *testing.T) {
	f, ctx := setup(t), context.Background()

	_, err := f.keys.Register(ctx, f.ana.ID, "EMAIL", "maria@example.com")
	wantError(t, err, pixkey.ErrKeyAlreadyExists)
	_, err = f.accounts.Create(ctx, "Other", "11144477735")
	wantError(t, err, account.ErrCPFAlreadyInUse)

	// Ana already has one key, so four of these ten fit.
	for _, err := range parallel(10, func(i int) error {
		_, err := f.keys.Register(ctx, f.ana.ID, "EMAIL", fmt.Sprintf("ana%d@example.com", i))
		return err
	}) {
		if err != nil {
			wantError(t, err, pixkey.ErrKeyLimitReached)
		}
	}
	keys, err := f.keys.ListByAccount(ctx, f.ana.ID)
	must(t, err)
	if len(keys) != pixkey.MaxPerAccount {
		t.Errorf("%d keys, want %d", len(keys), pixkey.MaxPerAccount)
	}

	must(t, f.keys.Delete(ctx, "maria@example.com", f.maria.ID))
	_, err = f.keys.GetByValue(ctx, "maria@example.com")
	wantError(t, err, pixkey.ErrKeyNotFound)
}

func TestMissingRows(t *testing.T) {
	setup(t)
	ctx, db := context.Background(), postgres.NewDB(pool)
	nobody := "00000000-0000-0000-0000-000000000000"
	_, err := postgres.NewAccountRepository(db).FindByID(ctx, nobody)
	wantError(t, err, account.ErrAccountNotFound)
	wantError(t, postgres.NewAccountRepository(db).Update(ctx, &account.Account{ID: nobody}), account.ErrAccountNotFound)
	_, err = postgres.NewTransactionRepository(db).FindByID(ctx, nobody)
	wantError(t, err, transaction.ErrTransactionNotFound)
	wantError(t, postgres.NewTransactionRepository(db).Update(ctx, &transaction.PixTransaction{ID: nobody}), transaction.ErrTransactionNotFound)
	wantError(t, postgres.NewPixKeyRepository(db).Delete(ctx, "nothing"), pixkey.ErrKeyNotFound)
}

func TestOutbox(t *testing.T) {
	f, ctx := setup(t), context.Background()
	_, err := f.accounts.Deposit(ctx, f.ana.ID, 10000)
	must(t, err)
	payment, err := f.payments.Initiate(ctx, f.ana.ID, "maria@example.com", "", 1000)
	must(t, err)
	must(t, f.payments.Process(ctx, payment.ID))

	errBroker := errors.New("broker is down")
	_, err = f.outbox.Deliver(ctx, 10, func(context.Context, []postgres.Message) error { return errBroker })
	wantError(t, err, errBroker)

	var topics []string
	sent, err := f.outbox.Deliver(ctx, 10, func(_ context.Context, messages []postgres.Message) error {
		for _, message := range messages {
			topics = append(topics, message.Topic)
			var event events.PaymentEvent
			must(t, json.Unmarshal(message.Payload, &event))
			if event.TransactionID != payment.ID || message.Key != payment.ID || event.AmountCents != 1000 {
				t.Errorf("message = %s", message.Payload)
			}
		}
		return nil
	})
	must(t, err)
	if sent != 2 || topics[0] != events.TopicPaymentInitiated || topics[1] != events.TopicPaymentCompleted {
		t.Errorf("sent %d to %v", sent, topics)
	}

	sent, err = f.outbox.Deliver(ctx, 10, func(context.Context, []postgres.Message) error { t.Error("nothing left to send"); return nil })
	must(t, err)
	if sent != 0 {
		t.Errorf("sent %d, want 0", sent)
	}
}

func TestCanceledContextStopsTheQueries(t *testing.T) {
	f := setup(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := f.payments.ListByAccount(ctx, f.ana.ID)
	wantError(t, err, context.Canceled)
	_, err = f.accounts.Deposit(ctx, f.ana.ID, 100)
	wantError(t, err, context.Canceled)
}
