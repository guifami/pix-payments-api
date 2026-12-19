// Package kafka receives payment events from the broker.
package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/guifami/pix-payments-api/internal/adapters/events"
	portin "github.com/guifami/pix-payments-api/internal/application/ports/in"
	"github.com/guifami/pix-payments-api/internal/domain/transaction"
	"github.com/guifami/pix-payments-api/internal/logger"

	"github.com/segmentio/kafka-go"
	"go.uber.org/zap"
)

const maxBackoff = 30 * time.Second

// Reader is the part of kafka.Reader that the consumer needs.
type Reader interface {
	FetchMessage(ctx context.Context) (kafka.Message, error)
	CommitMessages(ctx context.Context, messages ...kafka.Message) error
}

// Handler reacts to an event. An error means that the same event must be tried again.
type Handler func(ctx context.Context, event events.PaymentEvent) error

// Consumer reads a topic. It confirms a message only after the handler is done with it, so a crash
// or a database that is down delays a payment but never loses it.
type Consumer struct {
	reader  Reader
	handle  Handler
	backoff time.Duration
}

func NewConsumer(reader Reader, handle Handler, backoff time.Duration) *Consumer {
	return &Consumer{reader: reader, handle: handle, backoff: backoff}
}

// Run consumes until the context is canceled.
func (c *Consumer) Run(ctx context.Context) {
	for ctx.Err() == nil {
		message, err := c.reader.FetchMessage(ctx)
		if err != nil {
			c.wait(ctx, c.backoff, "message could not be read", err)
			continue
		}

		var event events.PaymentEvent
		if err := json.Unmarshal(message.Value, &event); err != nil {
			zap.L().Error("invalid message skipped",
				zap.String("topic", message.Topic), zap.Int64("offset", message.Offset), zap.Error(err))
		} else if !c.handleUntilDone(ctx, event) {
			return
		}

		if err := c.reader.CommitMessages(ctx, message); err != nil {
			c.wait(ctx, c.backoff, "message could not be confirmed", err)
		}
	}
}

// handleUntilDone returns false when the context ends before the handler succeeds.
func (c *Consumer) handleUntilDone(ctx context.Context, event events.PaymentEvent) bool {
	log := zap.L().With(zap.String("transaction_id", event.TransactionID))
	for backoff := c.backoff; ; backoff = min(backoff*2, maxBackoff) {
		err := c.handle(logger.WithContext(ctx, log), event)
		if err == nil {
			return true
		}
		if !c.wait(ctx, backoff, "event could not be handled, will try again", err) {
			return false
		}
	}
}

func (c *Consumer) wait(ctx context.Context, d time.Duration, reason string, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	zap.L().Error(reason, zap.Error(err), zap.Duration("wait", d))
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// ProcessPayment moves the money of an initiated payment. Kafka may deliver an event twice: the
// second time the payment is already processed and there is nothing to do.
func ProcessPayment(payments portin.PaymentUseCase) Handler {
	return func(ctx context.Context, event events.PaymentEvent) error {
		err := payments.Process(ctx, event.TransactionID)
		if errors.Is(err, transaction.ErrTransactionAlreadyProcessed) || errors.Is(err, transaction.ErrTransactionNotFound) {
			logger.FromContext(ctx).Warn("event ignored", zap.Error(err))
			return nil
		}
		return err
	}
}

// LogResult records how a payment ended.
func LogResult(ctx context.Context, event events.PaymentEvent) error {
	fields := []zap.Field{zap.String("status", event.Status), zap.Int64("amount_cents", event.AmountCents)}
	if event.FailureReason != nil {
		fields = append(fields, zap.String("failure_reason", *event.FailureReason))
	}
	logger.FromContext(ctx).Info("payment result received", fields...)
	return nil
}
