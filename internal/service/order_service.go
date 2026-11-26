package service

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"example.com/order-service/internal/order"
)

type OrderService struct {
	repository order.Repository
}

func NewOrderService(repository order.Repository) *OrderService {
	return &OrderService{repository: repository}
}

func (s *OrderService) Create(ctx context.Context, input order.CreateOrderInput) (order.Order, error) {
	total, err := totalPrice(input.Items)
	if err != nil {
		return order.Order{}, err
	}
	createdAt := time.Now().UTC()
	return s.repository.Create(ctx, order.Order{
		Items:      input.Items,
		TotalPrice: total,
		Status:     order.StatusNew,
		CreatedAt:  createdAt,
		History:    []order.StatusChange{{Status: order.StatusNew, ChangedAt: createdAt}},
	})
}

func totalPrice(items []order.Item) (int64, error) {
	if len(items) == 0 {
		return 0, fmt.Errorf("%w: at least one item is required", order.ErrInvalidOrder)
	}
	var total int64
	for index, item := range items {
		if strings.TrimSpace(item.Name) == "" || item.Quantity <= 0 || item.Price <= 0 {
			return 0, fmt.Errorf("%w: item %d requires a name, positive quantity and positive price", order.ErrInvalidOrder, index+1)
		}
		quantity := int64(item.Quantity)
		if item.Price > (math.MaxInt64-total)/quantity {
			return 0, fmt.Errorf("%w: total price is too large", order.ErrInvalidOrder)
		}
		total += item.Price * quantity
	}
	return total, nil
}

func (s *OrderService) GetByID(ctx context.Context, id int64) (order.Order, error) {
	return s.repository.GetByID(ctx, id)
}

func (s *OrderService) List(ctx context.Context) ([]order.Order, error) {
	return s.repository.List(ctx)
}

func (s *OrderService) UpdateStatus(ctx context.Context, id int64, status order.Status) (order.Order, error) {
	// TODO: validate the requested transition, update current status and history,
	// then persist the changed order.
	return order.Order{}, order.ErrNotImplemented
}

func (s *OrderService) History(ctx context.Context, id int64) ([]order.StatusChange, error) {
	// TODO: return status changes in chronological order.
	return nil, order.ErrNotImplemented
}
