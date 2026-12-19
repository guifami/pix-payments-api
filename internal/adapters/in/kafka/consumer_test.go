package kafka_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/guifami/pix-payments-api/internal/adapters/events"
	"github.com/guifami/pix-payments-api/internal/adapters/in/kafka"
	portin "github.com/guifami/pix-payments-api/internal/application/ports/in"
	"github.com/guifami/pix-payments-api/internal/domain/transaction"

	kafkago "github.com/segmentio/kafka-go"
)

// topic hands out its messages and then waits, like a topic without news.
type topic struct {
	messages  []string
	committed int
	failOnce  map[string]error
}

func (t *topic) fail(operation string) error {
	err := t.failOnce[operation]
	delete(t.failOnce, operation)
	return err
}

func (t *topic) FetchMessage(ctx context.Context) (kafkago.Message, error) {
	if err := t.fail("fetch"); err != nil {
		return kafkago.Message{}, err
	}
	if len(t.messages) == 0 {
		<-ctx.Done()
		return kafkago.Message{}, ctx.Err()
	}
	value := t.messages[0]
	t.messages = t.messages[1:]
	return kafkago.Message{Value: []byte(value)}, nil
}

func (t *topic) CommitMessages(context.Context, ...kafkago.Message) error {
	if err := t.fail("commit"); err != nil {
		return err
	}
	t.committed++
	return nil
}

var errTemporary = errors.New("try again")

// consume runs the consumer for a while on a clock that does not really wait.
func consume(t *testing.T, topic *topic, d time.Duration, handle kafka.Handler) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), d)
		defer cancel()
		kafka.NewConsumer(topic, handle, time.Second).Run(ctx)
	})
}

func TestConsumerConfirmsOnlyAfterTheHandlerSucceeds(t *testing.T) {
	topic := &topic{messages: []string{`{"transaction_id":"a"}`, `{"transaction_id":"b"}`}}
	var handled []string
	consume(t, topic, time.Minute, func(_ context.Context, event events.PaymentEvent) error {
		handled = append(handled, event.TransactionID)
		if len(handled) < 3 {
			return errTemporary
		}
		return nil
	})
	if want := []string{"a", "a", "a", "b"}; len(handled) != 4 || handled[2] != want[2] || handled[3] != want[3] {
		t.Errorf("handled = %v, want %v", handled, want)
	}
	if topic.committed != 2 {
		t.Errorf("committed = %d, want 2", topic.committed)
	}
}

func TestConsumerDoesNotConfirmWhatItCouldNotHandle(t *testing.T) {
	topic := &topic{messages: []string{`{"transaction_id":"a"}`}}
	consume(t, topic, time.Hour, func(context.Context, events.PaymentEvent) error { return errTemporary })
	if topic.committed != 0 {
		t.Errorf("committed = %d, want 0", topic.committed)
	}
}

func TestConsumerSurvivesInvalidMessagesAndBrokerFailures(t *testing.T) {
	topic := &topic{
		messages: []string{`not json`, `{"transaction_id":"a"}`},
		failOnce: map[string]error{"fetch": errTemporary, "commit": errTemporary},
	}
	handled := 0
	consume(t, topic, time.Minute, func(context.Context, events.PaymentEvent) error { handled++; return nil })
	if handled != 1 || topic.committed != 1 {
		t.Errorf("handled = %d, committed = %d", handled, topic.committed)
	}
}

func TestConsumerStopsWhileItWaits(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	topic := &topic{messages: []string{`{}`}}
	kafka.NewConsumer(topic, func(context.Context, events.PaymentEvent) error { cancel(); return errTemporary }, time.Hour).Run(ctx)
	if topic.committed != 0 {
		t.Errorf("committed = %d, want 0", topic.committed)
	}
}

type payments struct {
	portin.PaymentUseCase
	err error
}

func (p payments) Process(context.Context, string) error { return p.err }

func TestProcessPayment(t *testing.T) {
	for _, test := range []struct{ result, want error }{
		{nil, nil},
		{transaction.ErrTransactionAlreadyProcessed, nil},
		{transaction.ErrTransactionNotFound, nil},
		{errTemporary, errTemporary},
	} {
		if got := kafka.ProcessPayment(payments{err: test.result})(context.Background(), events.PaymentEvent{}); got != test.want {
			t.Errorf("result of %v = %v, want %v", test.result, got, test.want)
		}
	}
}

func TestLogResult(t *testing.T) {
	reason := "insufficient funds"
	for _, event := range []events.PaymentEvent{{Status: "COMPLETED"}, {Status: "FAILED", FailureReason: &reason}} {
		if err := kafka.LogResult(context.Background(), event); err != nil {
			t.Error(err)
		}
	}
}
