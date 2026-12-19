package out

import (
	"context"

	"github.com/guifami/pix-payments-api/internal/domain/transaction"
)

// EventPublisher announces the current status of a payment. When it is called inside a
// transaction, the event only exists if the transaction is committed.
type EventPublisher interface {
	Publish(ctx context.Context, payment *transaction.PixTransaction) error
}
