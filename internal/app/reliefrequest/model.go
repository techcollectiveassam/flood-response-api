package reliefrequest

import (
	"time"

	"github.com/google/uuid"
)

type ReliefRequest struct {
	ID            int64
	RefID         uuid.UUID
	DisasterID    int32
	DisasterRefID uuid.UUID
	CategoryID    int32
	CategoryCode  string
	CategoryName  string
	Description   string
	Urgency       string
	Status        string
	PeopleCount   *int32
	Latitude      *float64
	Longitude     *float64
	Address       string
	ContactMobile string
	RequesterName string
	CreatedBy     string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type Category struct {
	ID         int32
	DisasterID int32
	Code       string
	Name       string
}
