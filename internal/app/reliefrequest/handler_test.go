package reliefrequest

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/validation"
)

func setupRouter(handler *Handler) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/relief-requests", handler.CreateReliefRequest)
	router.GET("/relief-requests/:ref_id", handler.GetReliefRequestByRefID)
	return router
}

func registerJSONTagNames(t *testing.T) {
	t.Helper()
	v, ok := binding.Validator.Engine().(*validator.Validate)
	require.True(t, ok)
	validation.RegisterJSONTagNames(v)
}

func TestCreateReliefRequestValidationDetails(t *testing.T) {
	registerJSONTagNames(t)
	handler := NewHandler(NewService(&mockRepository{}))
	router := setupRouter(handler)

	t.Run("missing required fields", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/relief-requests", bytes.NewBufferString(`{}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)

		var resp struct {
			Error struct {
				Code    string            `json:"code"`
				Message string            `json:"message"`
				Details []apperror.Detail `json:"details"`
			} `json:"error"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.Equal(t, "invalid_request_body", resp.Error.Code)
		assert.Equal(t, "validation error", resp.Error.Message)
		assert.Equal(t, []apperror.Detail{
			{Field: "disaster_ref_id", Message: "disaster_ref_id is required"},
			{Field: "category_code", Message: "category_code is required"},
			{Field: "urgency", Message: "urgency is required"},
		}, resp.Error.Details)
	})

	t.Run("invalid urgency uses validation formatter", func(t *testing.T) {
		payload := `{"disaster_ref_id":"` + mockDisasterRefID.String() + `","category_code":"food","urgency":"critical","contact_mobile":"9999999999"}`
		req := httptest.NewRequest(http.MethodPost, "/relief-requests", bytes.NewBufferString(payload))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)

		var resp struct {
			Error struct {
				Code    string            `json:"code"`
				Details []apperror.Detail `json:"details"`
			} `json:"error"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.Equal(t, "invalid_request_body", resp.Error.Code)
		assert.Equal(t, []apperror.Detail{
			{Field: "urgency", Message: "urgency must be one of: low, medium, high"},
		}, resp.Error.Details)
	})
}

func TestCreateReliefRequestHandler(t *testing.T) {
	tests := []struct {
		name       string
		body       interface{}
		repo       *mockRepository
		wantStatus int
		wantCode   string
		wantErr    bool
	}{
		{
			name: "success",
			body: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "high",
				Description:   "Needs food supplies",
				PeopleCount:   int32Ptr(4),
				Location:      &Location{Latitude: float64Ptr(26.29), Longitude: float64Ptr(91.8)},
				ContactMobile: "9999999999",
			},
			repo:       &mockRepository{},
			wantStatus: http.StatusCreated,
		},
		{
			name:       "invalid json",
			body:       "invalid",
			repo:       &mockRepository{},
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_request_body",
			wantErr:    true,
		},
		{
			name: "missing contact and location",
			body: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "high",
			},
			repo:       &mockRepository{},
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_request_body",
			wantErr:    true,
		},
		{
			name: "whitespace-only contact mobile",
			body: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "high",
				ContactMobile: "   ",
			},
			repo:       &mockRepository{},
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_request_body",
			wantErr:    true,
		},
		{
			name: "location missing longitude",
			body: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "high",
				ContactMobile: "9999999999",
				Location:      &Location{Latitude: float64Ptr(26.29)},
			},
			repo:       &mockRepository{},
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_location",
			wantErr:    true,
		},
		{
			name: "disaster not found",
			body: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "high",
				ContactMobile: "9999999999",
			},
			repo:       &mockRepository{disasterErr: ErrDisasterNotFound},
			wantStatus: http.StatusNotFound,
			wantCode:   "disaster_not_found",
			wantErr:    true,
		},
		{
			name: "category not found",
			body: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "unknown",
				Urgency:       "high",
				ContactMobile: "9999999999",
			},
			repo:       &mockRepository{categoryErr: ErrCategoryNotFound},
			wantStatus: http.StatusNotFound,
			wantCode:   "relief_request_category_not_found",
			wantErr:    true,
		},
		{
			name: "repository internal error",
			body: CreateReliefRequestRequest{
				DisasterRefID: mockDisasterRefID.String(),
				CategoryCode:  "food",
				Urgency:       "high",
				ContactMobile: "9999999999",
			},
			repo:       &mockRepository{createErr: assert.AnError},
			wantStatus: http.StatusInternalServerError,
			wantCode:   "internal_error",
			wantErr:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := NewHandler(NewService(tt.repo))
			router := setupRouter(handler)

			var body []byte
			switch v := tt.body.(type) {
			case string:
				body = []byte(v)
			default:
				var err error
				body, err = json.Marshal(v)
				require.NoError(t, err)
			}

			req := httptest.NewRequest(http.MethodPost, "/relief-requests", bytes.NewBuffer(body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			router.ServeHTTP(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)

			if tt.wantErr {
				var resp struct {
					Error struct {
						Code    string `json:"code"`
						Message string `json:"message"`
					} `json:"error"`
				}
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
				assert.Equal(t, tt.wantCode, resp.Error.Code)
				assert.NotEmpty(t, resp.Error.Message)
				return
			}

			var resp struct {
				Data ReliefRequestResponse `json:"data"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
			assert.Equal(t, mockRefID.String(), resp.Data.RefID)
			assert.Equal(t, mockDisasterRefID.String(), resp.Data.DisasterRefID)
			assert.Equal(t, "food", resp.Data.Category.Code)
			assert.Equal(t, "Food & Water", resp.Data.Category.Name)
			assert.Equal(t, "pending", resp.Data.Status)
		})
	}
}

func TestGetReliefRequestByRefIDHandler(t *testing.T) {
	tests := []struct {
		name       string
		refIDParam string
		repo       *mockRepository
		wantStatus int
		wantCode   string
		wantErr    bool
	}{
		{
			name:       "success",
			refIDParam: mockRefID.String(),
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
			wantStatus: http.StatusOK,
		},
		{
			name:       "invalid uuid",
			refIDParam: "not-a-uuid",
			repo:       &mockRepository{},
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_id",
			wantErr:    true,
		},
		{
			name:       "not found",
			refIDParam: mockRefID.String(),
			repo:       &mockRepository{getByRefIDErr: ErrReliefRequestNotFound},
			wantStatus: http.StatusNotFound,
			wantCode:   "relief_request_not_found",
			wantErr:    true,
		},
		{
			name:       "repository error",
			refIDParam: mockRefID.String(),
			repo:       &mockRepository{getByRefIDErr: assert.AnError},
			wantStatus: http.StatusInternalServerError,
			wantCode:   "internal_error",
			wantErr:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := NewHandler(NewService(tt.repo))
			router := setupRouter(handler)

			req := httptest.NewRequest(http.MethodGet, "/relief-requests/"+tt.refIDParam, nil)
			w := httptest.NewRecorder()

			router.ServeHTTP(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)

			if tt.wantErr {
				var resp struct {
					Error struct {
						Code    string `json:"code"`
						Message string `json:"message"`
					} `json:"error"`
				}
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
				assert.Equal(t, tt.wantCode, resp.Error.Code)
				assert.NotEmpty(t, resp.Error.Message)
				return
			}

			var resp struct {
				Data ReliefRequestResponse `json:"data"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
			assert.Equal(t, mockRefID.String(), resp.Data.RefID)
			assert.Equal(t, mockDisasterRefID.String(), resp.Data.DisasterRefID)
			assert.Equal(t, "food", resp.Data.Category.Code)
		})
	}
}
