package service

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"example.com/order-service/internal/order"
)

type OrderService struct {
	repository order.Repository
	statusMu   sync.Mutex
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
	switch status {
	case order.StatusNew, order.StatusProcessing, order.StatusCompleted, order.StatusCancelled:
	default:
		return order.Order{}, order.ErrInvalidStatus
	}

	s.statusMu.Lock()
	defer s.statusMu.Unlock()

	current, err := s.repository.GetByID(ctx, id)
	if err != nil {
		return order.Order{}, err
	}
	if !canTransition(current.Status, status) {
		return order.Order{}, order.ErrInvalidStatusTransition
	}
	previousAt := current.CreatedAt
	if len(current.History) > 0 {
		previousAt = current.History[len(current.History)-1].ChangedAt
	}
	changedAt := time.Now().UTC()
	if changedAt.Before(previousAt) {
		changedAt = previousAt
	}
	current.Status = status
	current.History = append(current.History, order.StatusChange{Status: status, ChangedAt: changedAt})
	return s.repository.Update(ctx, current)
}

func canTransition(from, to order.Status) bool {
	switch from {
	case order.StatusNew:
		return to == order.StatusProcessing || to == order.StatusCancelled
	case order.StatusProcessing:
		return to == order.StatusCompleted || to == order.StatusCancelled
	default:
		return false
	}
}

func (s *OrderService) History(ctx context.Context, id int64) ([]order.StatusChange, error) {
	value, err := s.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return value.History, nil
}
