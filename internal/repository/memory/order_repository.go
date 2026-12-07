package memory

import (
	"context"
	"slices"
	"sync"

	"example.com/order-service/internal/order"
)

type OrderRepository struct {
	mu     sync.RWMutex
	items  []order.Order
	nextID int64
}

func NewOrderRepository() *OrderRepository {
	return &OrderRepository{
		items:  make([]order.Order, 0),
		nextID: 1,
	}
}

func (r *OrderRepository) Create(_ context.Context, value order.Order) (order.Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	value.ID = r.nextID
	r.items = append(r.items, cloneOrder(value))
	r.nextID++
	return cloneOrder(value), nil
}

func (r *OrderRepository) GetByID(_ context.Context, id int64) (order.Order, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if id <= 0 || id > int64(len(r.items)) {
		return order.Order{}, order.ErrOrderNotFound
	}
	return cloneOrder(r.items[id-1]), nil
}

func (r *OrderRepository) List(_ context.Context) ([]order.Order, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	orders := make([]order.Order, len(r.items))
	for index, value := range r.items {
		orders[index] = cloneOrder(value)
	}
	return orders, nil
}

func (r *OrderRepository) ChangeStatus(_ context.Context, id int64, transition func(order.Order) (order.StatusChange, error)) (order.Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if id <= 0 || id > int64(len(r.items)) {
		return order.Order{}, order.ErrOrderNotFound
	}
	value := cloneOrder(r.items[id-1])
	change, err := transition(value)
	if err != nil {
		return order.Order{}, err
	}
	value.Status = change.Status
	value.History = append(value.History, change)
	r.items[id-1] = value
	return cloneOrder(value), nil
}

func cloneOrder(value order.Order) order.Order {
	value.Items = slices.Clone(value.Items)
	value.History = slices.Clone(value.History)
	return value
}
