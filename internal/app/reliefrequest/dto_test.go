package reliefrequest

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
)

func float64Ptr(v float64) *float64 {
	return &v
}

func int32Ptr(v int32) *int32 {
	return &v
}

func TestCreateReliefRequestRequestValidate(t *testing.T) {
	tests := []struct {
		name     string
		req      CreateReliefRequestRequest
		wantErr  bool
		wantCode string
	}{
		{
			name: "valid with mobile only",
			req: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "high",
				ContactMobile: "9999999999",
			},
		},
		{
			name: "valid with location only",
			req: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "high",
				Location:      &Location{Latitude: float64Ptr(26.29), Longitude: float64Ptr(91.8)},
			},
		},
		{
			name: "valid with mobile and location",
			req: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "medium",
				ContactMobile: "9999999999",
				PeopleCount:   int32Ptr(4),
				Location:      &Location{Latitude: float64Ptr(-90), Longitude: float64Ptr(180)},
			},
		},
		{
			name: "valid with zero people count",
			req: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "low",
				ContactMobile: "9999999999",
				PeopleCount:   int32Ptr(0),
			},
		},
		{
			name: "valid with whitespace mobile when location provided",
			req: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "low",
				ContactMobile: "   ",
				Location:      &Location{Latitude: float64Ptr(26.29), Longitude: float64Ptr(91.8)},
			},
		},
		{
			name: "missing both contact mobile and location",
			req: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "high",
			},
			wantErr:  true,
			wantCode: "invalid_request_body",
		},
		{
			name: "whitespace-only contact mobile without location",
			req: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "high",
				ContactMobile: " \t\n ",
			},
			wantErr:  true,
			wantCode: "invalid_request_body",
		},
		{
			name: "empty location object without mobile",
			req: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "high",
				Location:      &Location{},
			},
			wantErr:  true,
			wantCode: "invalid_request_body",
		},
		{
			name: "negative people count",
			req: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "high",
				ContactMobile: "9999999999",
				PeopleCount:   int32Ptr(-1),
			},
			wantErr:  true,
			wantCode: "invalid_request_body",
		},
		{
			name: "location missing longitude even with mobile",
			req: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "high",
				ContactMobile: "9999999999",
				Location:      &Location{Latitude: float64Ptr(26.29)},
			},
			wantErr:  true,
			wantCode: "invalid_location",
		},
		{
			name: "location missing latitude",
			req: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "high",
				Location:      &Location{Longitude: float64Ptr(91.8)},
			},
			wantErr:  true,
			wantCode: "invalid_location",
		},
		{
			name: "latitude below -90",
			req: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "high",
				Location:      &Location{Latitude: float64Ptr(-90.1), Longitude: float64Ptr(91.8)},
			},
			wantErr:  true,
			wantCode: "invalid_location",
		},
		{
			name: "latitude above 90",
			req: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "high",
				Location:      &Location{Latitude: float64Ptr(90.1), Longitude: float64Ptr(91.8)},
			},
			wantErr:  true,
			wantCode: "invalid_location",
		},
		{
			name: "longitude below -180",
			req: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "high",
				Location:      &Location{Latitude: float64Ptr(26.29), Longitude: float64Ptr(-180.1)},
			},
			wantErr:  true,
			wantCode: "invalid_location",
		},
		{
			name: "longitude above 180",
			req: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "high",
				Location:      &Location{Latitude: float64Ptr(26.29), Longitude: float64Ptr(180.1)},
			},
			wantErr:  true,
			wantCode: "invalid_location",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.req.Validate()
			if tt.wantErr {
				require.Error(t, err)
				assert.Equal(t, tt.wantCode, apperror.Code(err))
				return
			}
			assert.NoError(t, err)
		})
	}
}

func TestToReliefRequestResponse(t *testing.T) {
	ist := time.FixedZone("IST", 5*3600+30*60)
	createdAt := time.Date(2026, 12, 5, 14, 0, 0, 0, ist)
	updatedAt := time.Date(2026, 12, 5, 14, 15, 0, 0, ist)

	t.Run("with location and optional fields", func(t *testing.T) {
		rr := &ReliefRequest{
			RefID:         mockRefID,
			DisasterRefID: mockDisasterRefID,
			CategoryCode:  "food",
			CategoryName:  "Food & Water",
			Urgency:       "high",
			Status:        "pending",
			Description:   "Needs food",
			PeopleCount:   int32Ptr(4),
			Latitude:      float64Ptr(26.29),
			Longitude:     float64Ptr(91.8),
			Address:       "Ward 3",
			ContactMobile: "9999999999",
			RequesterName: "Rakesh",
			CreatedAt:     createdAt,
			UpdatedAt:     updatedAt,
		}

		resp := toReliefRequestResponse(rr)

		assert.Equal(t, mockRefID.String(), resp.RefID)
		assert.Equal(t, mockDisasterRefID.String(), resp.DisasterRefID)
		assert.Equal(t, CategoryResponse{Code: "food", Name: "Food & Water"}, resp.Category)
		assert.Equal(t, "high", resp.Urgency)
		assert.Equal(t, "pending", resp.Status)
		assert.Equal(t, "Needs food", resp.Description)
		require.NotNil(t, resp.PeopleCount)
		assert.Equal(t, int32(4), *resp.PeopleCount)
		require.NotNil(t, resp.Location)
		assert.Equal(t, float64Ptr(26.29), resp.Location.Latitude)
		assert.Equal(t, float64Ptr(91.8), resp.Location.Longitude)
		assert.Equal(t, "Ward 3", resp.Address)
		assert.Equal(t, "9999999999", resp.ContactMobile)
		assert.Equal(t, "Rakesh", resp.RequesterName)
		assert.Equal(t, "2026-12-05T08:30:00Z", resp.CreatedAt)
		assert.Equal(t, "2026-12-05T08:45:00Z", resp.UpdatedAt)
	})

	t.Run("without location", func(t *testing.T) {
		rr := &ReliefRequest{
			RefID:         mockRefID,
			DisasterRefID: mockDisasterRefID,
			CategoryCode:  "food",
			CategoryName:  "Food & Water",
			Urgency:       "medium",
			Status:        "pending",
			ContactMobile: "9999999999",
			CreatedAt:     createdAt,
			UpdatedAt:     updatedAt,
		}

		resp := toReliefRequestResponse(rr)

		assert.Nil(t, resp.Location)
		assert.Nil(t, resp.PeopleCount)
		assert.Empty(t, resp.Description)
	})
}
