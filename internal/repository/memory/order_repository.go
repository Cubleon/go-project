package memory

import (
	"context"
	"slices"
	"sync"

	"example.com/order-service/internal/order"
)

type OrderRepository struct {
	mu     sync.RWMutex
	orders []order.Order // Orders are stored in creation order. IDs start at 1.
}

func NewOrderRepository() *OrderRepository {
	return &OrderRepository{}
}

func (r *OrderRepository) Create(_ context.Context, value order.Order) (order.Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	value.ID = int64(len(r.orders)) + 1
	r.orders = append(r.orders, cloneOrder(value))
	return cloneOrder(value), nil
}

func (r *OrderRepository) GetByID(_ context.Context, id int64) (order.Order, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if id <= 0 || id > int64(len(r.orders)) {
		return order.Order{}, order.ErrOrderNotFound
	}
	return cloneOrder(r.orders[id-1]), nil
}

func (r *OrderRepository) List(_ context.Context) ([]order.Order, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	orders := make([]order.Order, len(r.orders))
	for index, value := range r.orders {
		orders[index] = cloneOrder(value)
	}
	return orders, nil
}

func (r *OrderRepository) Update(_ context.Context, value order.Order) (order.Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if value.ID <= 0 || value.ID > int64(len(r.orders)) {
		return order.Order{}, order.ErrOrderNotFound
	}
	r.orders[value.ID-1] = cloneOrder(value)
	return cloneOrder(value), nil
}

func cloneOrder(value order.Order) order.Order {
	value.Items = slices.Clone(value.Items)
	value.History = slices.Clone(value.History)
	return value
}
