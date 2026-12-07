package service_test

import (
	"context"
	"math"
	"testing"
	"time"

	"example.com/order-service/internal/order"
	"example.com/order-service/internal/service"
	"github.com/stretchr/testify/require"
)

type stubRepository struct {
	create  func(order.Order) (order.Order, error)
	getByID func(int64) (order.Order, error)
	list    func() ([]order.Order, error)
	update  func(order.Order) (order.Order, error)
}

func (s stubRepository) Create(_ context.Context, value order.Order) (order.Order, error) {
	return s.create(value)
}

func (s stubRepository) GetByID(_ context.Context, id int64) (order.Order, error) {
	return s.getByID(id)
}

func (s stubRepository) List(_ context.Context) ([]order.Order, error) {
	return s.list()
}

func (s stubRepository) ChangeStatus(_ context.Context, id int64, transition func(order.Order) (order.StatusChange, error)) (order.Order, error) {
	value, err := s.getByID(id)
	if err != nil {
		return order.Order{}, err
	}
	change, err := transition(value)
	if err != nil {
		return order.Order{}, err
	}
	value.Status = change.Status
	value.History = append(value.History, change)
	return s.update(value)
}

func TestCreate(t *testing.T) {
	item := order.Item{Name: "Keyboard", Quantity: 2, Price: 500_000}
	tests := []struct {
		name    string
		items   []order.Item
		total   int64
		wantErr error
	}{
		{
			name:  "multiple items",
			items: []order.Item{item, {Name: "Mouse", Quantity: 3, Price: 200_000}},
			total: 1_600_000,
		},
		{
			name:  "largest representable total",
			items: []order.Item{{Name: "Keyboard", Quantity: 1, Price: math.MaxInt64}},
			total: math.MaxInt64,
		},
		{name: "no items", wantErr: order.ErrInvalidOrder},
		{name: "empty name", items: []order.Item{{Quantity: 1, Price: 1}}, wantErr: order.ErrInvalidOrder},
		{name: "blank name", items: []order.Item{{Name: " \t", Quantity: 1, Price: 1}}, wantErr: order.ErrInvalidOrder},
		{name: "name contains a null character", items: []order.Item{{Name: "Key\x00board", Quantity: 1, Price: 1}}, wantErr: order.ErrInvalidOrder},
		{name: "zero quantity", items: []order.Item{{Name: "Keyboard", Price: 1}}, wantErr: order.ErrInvalidOrder},
		{name: "negative quantity", items: []order.Item{{Name: "Keyboard", Quantity: -1, Price: 1}}, wantErr: order.ErrInvalidOrder},
		{name: "zero price", items: []order.Item{{Name: "Keyboard", Quantity: 1}}, wantErr: order.ErrInvalidOrder},
		{name: "negative price", items: []order.Item{{Name: "Keyboard", Quantity: 1, Price: -1}}, wantErr: order.ErrInvalidOrder},
		{
			name:    "item cost exceeds the integer limit",
			items:   []order.Item{{Name: "Keyboard", Quantity: 2, Price: math.MaxInt64}},
			wantErr: order.ErrInvalidOrder,
		},
		{
			name:    "combined cost exceeds the integer limit",
			items:   []order.Item{item, {Name: "Mouse", Quantity: 1, Price: math.MaxInt64}},
			wantErr: order.ErrInvalidOrder,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := stubRepository{create: func(value order.Order) (order.Order, error) {
				require.NoError(t, tt.wantErr, "invalid orders must not reach the repository")
				value.ID = 42
				return value, nil
			}}
			value, err := service.NewOrderService(repository).Create(context.Background(), order.CreateOrderInput{Items: tt.items})
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.EqualValues(t, 42, value.ID)
			require.Equal(t, tt.items, value.Items)
			require.Equal(t, tt.total, value.TotalPrice)
			require.Equal(t, order.StatusNew, value.Status)
			require.False(t, value.CreatedAt.IsZero())
			require.Equal(t, []order.StatusChange{{Status: order.StatusNew, ChangedAt: value.CreatedAt}}, value.History)
		})
	}
}

func TestGetByID(t *testing.T) {
	stored := order.Order{ID: 42, Status: order.StatusNew}
	tests := []struct {
		name    string
		id      int64
		want    order.Order
		wantErr error
	}{
		{name: "existing", id: stored.ID, want: stored},
		{name: "missing", id: 10, wantErr: order.ErrOrderNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := stubRepository{getByID: func(id int64) (order.Order, error) {
				require.Equal(t, tt.id, id)
				return tt.want, tt.wantErr
			}}
			value, err := service.NewOrderService(repository).GetByID(context.Background(), tt.id)
			require.ErrorIs(t, err, tt.wantErr)
			require.Equal(t, tt.want, value)
		})
	}
}

func TestList(t *testing.T) {
	tests := []struct {
		name   string
		orders []order.Order
	}{
		{name: "empty", orders: []order.Order{}},
		{name: "populated", orders: []order.Order{{ID: 1, Status: order.StatusNew}, {ID: 2, Status: order.StatusCompleted}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := stubRepository{list: func() ([]order.Order, error) { return tt.orders, nil }}
			values, err := service.NewOrderService(repository).List(context.Background())
			require.NoError(t, err)
			require.Equal(t, tt.orders, values)
		})
	}
}

func TestUpdateStatus(t *testing.T) {
	tests := []struct {
		name    string
		from    order.Status
		to      order.Status
		wantErr error
	}{
		{name: "start processing", from: order.StatusNew, to: order.StatusProcessing},
		{name: "cancel new", from: order.StatusNew, to: order.StatusCancelled},
		{name: "complete processing", from: order.StatusProcessing, to: order.StatusCompleted},
		{name: "cancel processing", from: order.StatusProcessing, to: order.StatusCancelled},
		{name: "skip processing", from: order.StatusNew, to: order.StatusCompleted, wantErr: order.ErrInvalidStatusTransition},
		{name: "return to new", from: order.StatusProcessing, to: order.StatusNew, wantErr: order.ErrInvalidStatusTransition},
		{name: "keep current status", from: order.StatusNew, to: order.StatusNew, wantErr: order.ErrInvalidStatusTransition},
		{name: "change completed", from: order.StatusCompleted, to: order.StatusCancelled, wantErr: order.ErrInvalidStatusTransition},
		{name: "change cancelled", from: order.StatusCancelled, to: order.StatusProcessing, wantErr: order.ErrInvalidStatusTransition},
		{name: "unknown status", from: order.StatusNew, to: "shipped", wantErr: order.ErrInvalidStatus},
		{name: "empty status", from: order.StatusNew, wantErr: order.ErrInvalidStatus},
		{name: "missing order", to: order.StatusProcessing, wantErr: order.ErrOrderNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recordedAt := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
			initial := order.StatusChange{Status: tt.from, ChangedAt: recordedAt}
			stored := order.Order{ID: 42, Status: tt.from, CreatedAt: recordedAt, History: []order.StatusChange{initial}}
			repository := stubRepository{
				getByID: func(id int64) (order.Order, error) {
					require.Equal(t, stored.ID, id)
					require.NotErrorIs(t, tt.wantErr, order.ErrInvalidStatus, "invalid statuses must not reach the repository")
					if tt.from == "" {
						return order.Order{}, order.ErrOrderNotFound
					}
					return stored, nil
				},
				update: func(value order.Order) (order.Order, error) {
					require.NoError(t, tt.wantErr, "invalid transitions must not write to storage")
					require.Equal(t, stored.ID, value.ID)
					stored = value
					return stored, nil
				},
			}
			value, err := service.NewOrderService(repository).UpdateStatus(context.Background(), stored.ID, tt.to)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				require.Equal(t, tt.from, stored.Status)
				require.Equal(t, []order.StatusChange{initial}, stored.History)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.to, value.Status)
			require.Len(t, value.History, 2)
			require.Equal(t, initial, value.History[0])
			require.Equal(t, tt.to, value.History[1].Status)
			require.False(t, value.History[1].ChangedAt.Before(recordedAt))
		})
	}
}

func TestHistory(t *testing.T) {
	tests := []struct {
		name      string
		createdAt time.Time
		wantErr   error
	}{
		{name: "chronological", createdAt: time.Now().UTC().Add(-time.Hour)},
		{name: "clock moved backwards", createdAt: time.Now().UTC().Add(time.Hour)},
		{name: "missing order", wantErr: order.ErrOrderNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			stored := order.Order{
				ID:        42,
				Status:    order.StatusNew,
				CreatedAt: tt.createdAt,
				History:   []order.StatusChange{{Status: order.StatusNew, ChangedAt: tt.createdAt}},
			}
			repository := stubRepository{
				getByID: func(id int64) (order.Order, error) {
					require.Equal(t, stored.ID, id)
					return stored, tt.wantErr
				},
				update: func(value order.Order) (order.Order, error) {
					require.Equal(t, stored.ID, value.ID)
					stored = value
					return stored, nil
				},
			}
			orders := service.NewOrderService(repository)
			if tt.wantErr != nil {
				history, err := orders.History(ctx, stored.ID)
				require.ErrorIs(t, err, tt.wantErr)
				require.Nil(t, history)
				return
			}
			wantStatuses := []order.Status{order.StatusNew, order.StatusProcessing, order.StatusCompleted}
			for _, next := range wantStatuses[1:] {
				_, err := orders.UpdateStatus(ctx, stored.ID, next)
				require.NoError(t, err)
			}
			history, err := orders.History(ctx, stored.ID)
			require.NoError(t, err)
			require.Len(t, history, len(wantStatuses))
			previousAt := tt.createdAt
			for i, entry := range history {
				require.Equal(t, wantStatuses[i], entry.Status)
				require.False(t, entry.ChangedAt.Before(previousAt))
				previousAt = entry.ChangedAt
			}
		})
	}
}
