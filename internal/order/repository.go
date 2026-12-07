package order

import "context"

// Repository describes the storage operations required by the business layer.
type Repository interface {
	Create(ctx context.Context, value Order) (Order, error)
	GetByID(ctx context.Context, id int64) (Order, error)
	List(ctx context.Context) ([]Order, error)
	// ChangeStatus evaluates the transition against the locked order and stores the change atomically.
	ChangeStatus(ctx context.Context, id int64, transition func(Order) (StatusChange, error)) (Order, error)
}
