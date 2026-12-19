package events_test

import (
	"testing"

	"github.com/guifami/pix-payments-api/internal/adapters/events"
	"github.com/guifami/pix-payments-api/internal/domain/transaction"
)

func TestTopicFor(t *testing.T) {
	for status, want := range map[transaction.TransactionStatus]string{
		transaction.Pending:   events.TopicPaymentInitiated,
		transaction.Completed: events.TopicPaymentCompleted,
		transaction.Failed:    events.TopicPaymentFailed,
	} {
		if got := events.TopicFor(status); got != want {
			t.Errorf("topic of %s = %s, want %s", status, got, want)
		}
	}
}
