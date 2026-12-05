package reliefrequest

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
)

func TestCreateReliefRequest(t *testing.T) {
	tests := []struct {
		name              string
		req               CreateReliefRequestRequest
		repo              *mockRepository
		wantErr           bool
		wantCode          string
		wantErrIs         error
		wantDisasterCalls int
		wantCategoryCalls int
		wantCreateCalls   int
	}{
		{
			name: "success with mobile and location",
			req: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "high",
				Description:   "Family stranded",
				PeopleCount:   int32Ptr(4),
				Location:      &Location{Latitude: float64Ptr(26.29), Longitude: float64Ptr(91.8)},
				Address:       "Near river bank",
				ContactMobile: "9999999999",
				RequesterName: "Rakesh",
			},
			repo:              &mockRepository{},
			wantDisasterCalls: 1,
			wantCategoryCalls: 1,
			wantCreateCalls:   1,
		},
		{
			name: "success with mobile only",
			req: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "low",
				ContactMobile: "9999999999",
			},
			repo:              &mockRepository{},
			wantDisasterCalls: 1,
			wantCategoryCalls: 1,
			wantCreateCalls:   1,
		},
		{
			name: "validation error stops before repository",
			req: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "high",
				ContactMobile: "   ",
			},
			repo:     &mockRepository{},
			wantErr:  true,
			wantCode: "invalid_request_body",
		},
		{
			name: "invalid urgency",
			req: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "critical",
				ContactMobile: "9999999999",
			},
			repo:     &mockRepository{},
			wantErr:  true,
			wantCode: "invalid_request_body",
		},
		{
			name: "invalid disaster ref id",
			req: CreateReliefRequestRequest{
				DisasterRefID: "not-a-uuid",
				CategoryCode:  "food",
				Urgency:       "high",
				ContactMobile: "9999999999",
			},
			repo:      &mockRepository{},
			wantErr:   true,
			wantErrIs: ErrInvalidDisasterRef,
		},
		{
			name: "disaster not found",
			req: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "high",
				ContactMobile: "9999999999",
			},
			repo:              &mockRepository{disasterErr: ErrDisasterNotFound},
			wantErr:           true,
			wantErrIs:         ErrDisasterNotFound,
			wantDisasterCalls: 1,
		},
		{
			name: "category not found",
			req: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "unknown",
				Urgency:       "high",
				ContactMobile: "9999999999",
			},
			repo:              &mockRepository{categoryErr: ErrCategoryNotFound},
			wantErr:           true,
			wantErrIs:         ErrCategoryNotFound,
			wantDisasterCalls: 1,
			wantCategoryCalls: 1,
		},
		{
			name: "repository create error",
			req: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "medium",
				ContactMobile: "9999999999",
			},
			repo:              &mockRepository{createErr: assert.AnError},
			wantErr:           true,
			wantErrIs:         assert.AnError,
			wantDisasterCalls: 1,
			wantCategoryCalls: 1,
			wantCreateCalls:   1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := NewService(tt.repo)

			resp, err := svc.CreateReliefRequest(context.Background(), tt.req)

			assert.Equal(t, tt.wantDisasterCalls, tt.repo.getDisasterCalls)
			assert.Equal(t, tt.wantCategoryCalls, tt.repo.getCategoryCalls)
			assert.Equal(t, tt.wantCreateCalls, tt.repo.createCalls)

			if tt.wantErr {
				require.Error(t, err)
				assert.Nil(t, resp)
				if tt.wantErrIs != nil {
					assert.ErrorIs(t, err, tt.wantErrIs)
				}
				if tt.wantCode != "" {
					assert.Equal(t, tt.wantCode, apperror.Code(err))
				}
				return
			}

			require.NoError(t, err)
			require.NotNil(t, resp)
			assert.Equal(t, mockRefID, resp.RefID)
			assert.Equal(t, mockDisasterRefID, resp.DisasterRefID)
			assert.Equal(t, tt.req.CategoryCode, resp.CategoryCode)
			assert.Equal(t, "Food & Water", resp.CategoryName)
			assert.Equal(t, tt.req.Urgency, resp.Urgency)
			assert.Equal(t, "pending", resp.Status)
			assert.Equal(t, tt.req.ContactMobile, resp.ContactMobile)
			if tt.req.Location != nil {
				assert.Equal(t, tt.req.Location.Latitude, resp.Latitude)
				assert.Equal(t, tt.req.Location.Longitude, resp.Longitude)
			} else {
				assert.Nil(t, resp.Latitude)
				assert.Nil(t, resp.Longitude)
			}
		})
	}
}

func TestGetReliefRequestByRefID(t *testing.T) {
	tests := []struct {
		name      string
		repo      *mockRepository
		wantErr   bool
		wantErrIs error
	}{
		{
			name: "success",
			repo: &mockRepository{
				getByRefIDResult: &ReliefRequest{
					ID:            10,
					RefID:         mockRefID,
					DisasterID:    7,
					DisasterRefID: mockDisasterRefID,
					CategoryID:    3,
					CategoryCode:  "food",
					CategoryName:  "Food & Water",
					Urgency:       "high",
					Status:        "pending",
					ContactMobile: "9999999999",
					CreatedAt:     mockCreatedAt,
					UpdatedAt:     mockUpdatedAt,
				},
			},
		},
		{
			name:      "not found",
			repo:      &mockRepository{getByRefIDErr: ErrReliefRequestNotFound},
			wantErr:   true,
			wantErrIs: ErrReliefRequestNotFound,
		},
		{
			name:      "repository error",
			repo:      &mockRepository{getByRefIDErr: assert.AnError},
			wantErr:   true,
			wantErrIs: assert.AnError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := NewService(tt.repo)

			resp, err := svc.GetReliefRequestByRefID(context.Background(), mockRefID)

			assert.Equal(t, 1, tt.repo.getByRefIDCalls)
			if tt.wantErr {
				require.Error(t, err)
				assert.Nil(t, resp)
				assert.ErrorIs(t, err, tt.wantErrIs)
				return
			}

			require.NoError(t, err)
			require.NotNil(t, resp)
			assert.Equal(t, mockRefID, resp.RefID)
			assert.Equal(t, uuid.MustParse(mockDisasterRefID.String()), resp.DisasterRefID)
			assert.Equal(t, "food", resp.CategoryCode)
		})
	}
}
