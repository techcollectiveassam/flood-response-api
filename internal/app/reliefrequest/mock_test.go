package reliefrequest

import (
	"context"
	"time"

	"github.com/google/uuid"
)

var (
	mockRefID         = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	mockDisasterRefID = uuid.MustParse("22222222-2222-2222-2222-222222222222")
	mockCreatedAt     = time.Date(2026, 12, 5, 8, 30, 0, 0, time.UTC)
	mockUpdatedAt     = time.Date(2026, 12, 5, 8, 35, 0, 0, time.UTC)
)

type mockRepository struct {
	disasterID        int32
	disasterErr       error
	category          *Category
	categoryErr       error
	createErr         error
	getByRefIDResult  *ReliefRequest
	getByRefIDErr     error
	getDisasterCalls  int
	getCategoryCalls  int
	createCalls       int
	getByRefIDCalls   int
	lastDisasterRefID uuid.UUID
	lastCategoryCode  string
	lastCreated       *ReliefRequest
}

func (m *mockRepository) GetDisasterIDByRefID(ctx context.Context, refID uuid.UUID) (int32, error) {
	m.getDisasterCalls++
	m.lastDisasterRefID = refID
	if m.disasterErr != nil {
		return 0, m.disasterErr
	}
	if m.disasterID != 0 {
		return m.disasterID, nil
	}
	return 7, nil
}

func (m *mockRepository) GetCategoryByCode(ctx context.Context, disasterID int32, categoryCode string) (*Category, error) {
	m.getCategoryCalls++
	m.lastCategoryCode = categoryCode
	if m.categoryErr != nil {
		return nil, m.categoryErr
	}
	if m.category != nil {
		return m.category, nil
	}
	return &Category{
		ID:         3,
		DisasterID: disasterID,
		Code:       categoryCode,
		Name:       "Food & Water",
	}, nil
}

func (m *mockRepository) Create(ctx context.Context, r *ReliefRequest) error {
	m.createCalls++
	if m.createErr != nil {
		return m.createErr
	}
	r.ID = 10
	r.RefID = mockRefID
	r.Status = "pending"
	r.CreatedAt = mockCreatedAt
	r.UpdatedAt = mockUpdatedAt
	copied := *r
	m.lastCreated = &copied
	return nil
}

func (m *mockRepository) GetByRefID(ctx context.Context, refID uuid.UUID) (*ReliefRequest, error) {
	m.getByRefIDCalls++
	if m.getByRefIDErr != nil {
		return nil, m.getByRefIDErr
	}
	return m.getByRefIDResult, nil
}
