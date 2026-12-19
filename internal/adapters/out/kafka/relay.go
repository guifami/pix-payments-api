// Package kafka sends the stored events to the broker.
package kafka

import (
	"context"
	"time"

	"github.com/guifami/pix-payments-api/internal/adapters/out/postgres"

	"github.com/segmentio/kafka-go"
	"go.uber.org/zap"
)

const batchSize = 100

// Outbox is where the events wait.
type Outbox interface {
	Deliver(ctx context.Context, limit int, send func(ctx context.Context, messages []postgres.Message) error) (int, error)
}

// Writer is the part of kafka.Writer that the relay needs.
type Writer interface {
	WriteMessages(ctx context.Context, messages ...kafka.Message) error
}

func NewWriter(broker string) *kafka.Writer {
	return &kafka.Writer{
		Addr:         kafka.TCP(broker),
		Balancer:     &kafka.Hash{}, // Events of the same payment keep their order.
		RequiredAcks: kafka.RequireAll,
		BatchTimeout: 10 * time.Millisecond,
	}
}

// Relay moves events from the outbox to Kafka.
type Relay struct {
	outbox   Outbox
	writer   Writer
	interval time.Duration
}

func NewRelay(outbox Outbox, writer Writer, interval time.Duration) *Relay {
	return &Relay{outbox: outbox, writer: writer, interval: interval}
}

// Run sends events until the context is canceled. While Kafka is down they wait in the database.
func (r *Relay) Run(ctx context.Context) {
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()

	for {
		sent, err := r.outbox.Deliver(ctx, batchSize, r.send)
		if err != nil && ctx.Err() == nil {
			zap.L().Error("events could not be sent, will try again", zap.Error(err))
		}
		if sent == batchSize {
			continue // There is probably more waiting.
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (r *Relay) send(ctx context.Context, messages []postgres.Message) error {
	batch := make([]kafka.Message, len(messages))
	for i, message := range messages {
		batch[i] = kafka.Message{Topic: message.Topic, Key: []byte(message.Key), Value: message.Payload}
	}
	return r.writer.WriteMessages(ctx, batch...)
}
