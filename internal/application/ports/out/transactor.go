package out

import "context"

// Transactor runs fn in one database transaction: either everything that fn stores is kept or
// nothing is. The repositories join the transaction through the context that fn receives.
type Transactor interface {
	WithinTransaction(ctx context.Context, fn func(ctx context.Context) error) error
}
