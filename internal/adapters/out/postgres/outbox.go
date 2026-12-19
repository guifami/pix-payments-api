package postgres

import (
	"context"
	"encoding/json"

	"github.com/guifami/pix-payments-api/internal/adapters/events"
	"github.com/guifami/pix-payments-api/internal/domain/transaction"

	"github.com/lib/pq"
)

// Message is an event waiting to be sent.
type Message struct {
	ID      int64
	Topic   string
	Key     string
	Payload []byte
}

// Outbox implements portout.EventPublisher by storing the event next to the data that it
// announces. Both are committed together, so an event is never lost and never announces
// something that was rolled back.
type Outbox struct {
	db *DB
}

func NewOutbox(db *DB) *Outbox {
	return &Outbox{db: db}
}

func (o *Outbox) Publish(ctx context.Context, payment *transaction.PixTransaction) error {
	payload, err := json.Marshal(events.NewPaymentEvent(payment))
	if err != nil {
		return err
	}
	_, err = o.db.conn(ctx).ExecContext(ctx,
		`INSERT INTO outbox_events (topic, message_key, payload) VALUES ($1, $2, $3)`,
		events.TopicFor(payment.Status), payment.ID, payload,
	)
	return err
}

// Deliver hands the oldest messages to send and removes them only if it succeeds. Messages may be
// sent twice after a failure, never zero times. Instances skip the rows that another one is sending.
func (o *Outbox) Deliver(ctx context.Context, limit int, send func(ctx context.Context, messages []Message) error) (int, error) {
	var messages []Message
	err := o.db.WithinTransaction(ctx, func(ctx context.Context) error {
		var err error
		messages, err = list(ctx, o.db, scanMessage,
			`SELECT id, topic, message_key, payload FROM outbox_events ORDER BY id LIMIT $1 FOR UPDATE SKIP LOCKED`, limit)
		if err != nil || len(messages) == 0 {
			return err
		}
		if err := send(ctx, messages); err != nil {
			return err
		}

		ids := make([]int64, len(messages))
		for i, message := range messages {
			ids[i] = message.ID
		}
		_, err = o.db.conn(ctx).ExecContext(ctx, `DELETE FROM outbox_events WHERE id = ANY($1)`, pq.Array(ids))
		return err
	})
	if err != nil {
		return 0, err
	}
	return len(messages), nil
}

func scanMessage(row scanner) (*Message, error) {
	var message Message
	err := row.Scan(&message.ID, &message.Topic, &message.Key, &message.Payload)
	return &message, err
}
