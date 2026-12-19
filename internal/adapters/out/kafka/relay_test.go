package kafka_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/guifami/pix-payments-api/internal/adapters/out/kafka"
	"github.com/guifami/pix-payments-api/internal/adapters/out/postgres"

	kafkago "github.com/segmentio/kafka-go"
)

type outbox struct{ waiting []postgres.Message }

func (o *outbox) Deliver(ctx context.Context, limit int, send func(context.Context, []postgres.Message) error) (int, error) {
	batch := o.waiting[:min(limit, len(o.waiting))]
	if len(batch) == 0 {
		return 0, nil
	}
	if err := send(ctx, batch); err != nil {
		return 0, err
	}
	o.waiting = o.waiting[len(batch):]
	return len(batch), nil
}

type broker struct {
	failures int
	received []kafkago.Message
}

func (b *broker) WriteMessages(_ context.Context, messages ...kafkago.Message) error {
	if b.failures > 0 {
		b.failures--
		return errors.New("broker is down")
	}
	b.received = append(b.received, messages...)
	return nil
}

func TestRelaySendsEverythingEvenAfterFailures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		waiting := make([]postgres.Message, 250)
		for i := range waiting {
			waiting[i] = postgres.Message{Topic: "pix.payment.initiated", Key: "id", Payload: []byte("{}")}
		}
		outbox, broker := &outbox{waiting: waiting}, &broker{failures: 3}

		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		kafka.NewRelay(outbox, broker, time.Second).Run(ctx)

		if len(broker.received) != 250 || len(outbox.waiting) != 0 {
			t.Errorf("received %d and left %d", len(broker.received), len(outbox.waiting))
		}
		if message := broker.received[0]; message.Topic != "pix.payment.initiated" || string(message.Key) != "id" {
			t.Errorf("message = %+v", message)
		}
	})
}

func TestWriterWaitsForTheBroker(t *testing.T) {
	if writer := kafka.NewWriter("localhost:9092"); writer.RequiredAcks != kafkago.RequireAll {
		t.Errorf("acks = %v, want all", writer.RequiredAcks)
	}
}
