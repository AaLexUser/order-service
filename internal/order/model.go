package order

import "time"

type Status string

const (
	StatusNew        Status = "new"
	StatusProcessing Status = "processing"
	StatusCompleted  Status = "completed"
	StatusCancelled  Status = "cancelled"
)

func IsKnownStatus(status Status) bool {
	switch status {
	case StatusNew, StatusProcessing, StatusCompleted, StatusCancelled:
		return true
	default:
		return false
	}
}

func IsValidTransition(from, to Status) bool {
	switch from {
	case StatusNew:
		return to == StatusProcessing || to == StatusCancelled
	case StatusProcessing:
		return to == StatusCompleted || to == StatusCancelled
	default:
		return false
	}
}

type Item struct {
	Name     string `json:"name" example:"Keyboard"`
	Quantity int    `json:"quantity" example:"2" minimum:"1"`
	Price    int64  `json:"price" example:"150000" minimum:"1"`
}

type StatusChange struct {
	Status    Status    `json:"status"`
	ChangedAt time.Time `json:"changed_at"`
}

type Order struct {
	ID             int64          `json:"id" example:"1"`
	Items          []Item         `json:"items"`
	TotalPrice     int64          `json:"total_price" example:"300000"`
	Status         Status         `json:"status"`
	CreatedAt      time.Time      `json:"created_at"`
	History        []StatusChange `json:"-"`
	IdempotencyKey string         `json:"-"`
}

type CreateOrderInput struct {
	Items          []Item `json:"items"`
	IdempotencyKey string `json:"-"`
}

type UpdateStatusInput struct {
	Status Status `json:"status" example:"processing"`
}
