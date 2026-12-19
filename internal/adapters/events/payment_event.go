// Package events is the contract of the messages, shared by who sends and who receives them.
package events

import (
	"time"

	"github.com/guifami/pix-payments-api/internal/domain/transaction"
)

const (
	TopicPaymentInitiated = "pix.payment.initiated"
	TopicPaymentCompleted = "pix.payment.completed"
	TopicPaymentFailed    = "pix.payment.failed"
)

// Topics lists every topic that the application needs.
var Topics = []string{TopicPaymentInitiated, TopicPaymentCompleted, TopicPaymentFailed}

// PaymentEvent is the message of every payment topic.
type PaymentEvent struct {
	TransactionID  string    `json:"transaction_id"`
	PayerAccountID string    `json:"payer_account_id"`
	ReceiverKey    string    `json:"receiver_key"`
	AmountCents    int64     `json:"amount_cents"`
	Status         string    `json:"status"`
	OccurredAt     time.Time `json:"occurred_at"`
	FailureReason  *string   `json:"failure_reason,omitempty"`
}

func NewPaymentEvent(payment *transaction.PixTransaction) PaymentEvent {
	return PaymentEvent{
		TransactionID:  payment.ID,
		PayerAccountID: payment.PayerAccountID,
		ReceiverKey:    payment.ReceiverKey,
		AmountCents:    payment.Amount.Cents(),
		Status:         string(payment.Status),
		OccurredAt:     time.Now().UTC(),
		FailureReason:  payment.FailureReason,
	}
}

// TopicFor returns the topic that announces a status.
func TopicFor(status transaction.TransactionStatus) string {
	switch status {
	case transaction.Completed:
		return TopicPaymentCompleted
	case transaction.Failed:
		return TopicPaymentFailed
	default:
		return TopicPaymentInitiated
	}
}
