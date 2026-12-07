package order

import "time"

type Status string

const (
	StatusNew        Status = "new"
	StatusProcessing Status = "processing"
	StatusCompleted  Status = "completed"
	StatusCancelled  Status = "cancelled"
)

type Item struct {
	Name     string `json:"name" binding:"required,min=1"`
	Quantity int    `json:"quantity" binding:"required,min=1"`
	Price    int64  `json:"price" binding:"required,min=1" format:"int64"`
}

type StatusChange struct {
	Status    Status    `json:"status" binding:"required"`
	ChangedAt time.Time `json:"changed_at" binding:"required" format:"date-time"`
}

type Order struct {
	ID         int64          `json:"id" binding:"required,min=1" format:"int64"`
	Items      []Item         `json:"items" binding:"required,min=1"`
	TotalPrice int64          `json:"total_price" binding:"required,min=1" format:"int64"`
	Status     Status         `json:"status" binding:"required"`
	CreatedAt  time.Time      `json:"created_at" binding:"required" format:"date-time"`
	History    []StatusChange `json:"-"`
}

type CreateOrderInput struct {
	Items []Item `json:"items" binding:"required,min=1"`
}

type UpdateStatusInput struct {
	Status Status `json:"status" binding:"required"`
}
