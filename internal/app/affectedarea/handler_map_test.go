package affectedarea

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testMapQuery = "disaster_ref_id=3f2a9c1e-7b4d-4e2a-9c1e-5d6f7a8b9c0d&bbox=91.5,25.9,92.1,26.3&zoom=12"

func setupMapRouter(repo *mockRepository) *gin.Engine {
	gin.SetMode(gin.TestMode)
	handler := NewHandler(newTestService(repo))
	router := gin.New()
	router.GET("/map/affected-areas", handler.ListAffectedAreasMap)
	return router
}

func TestListAffectedAreasMap(t *testing.T) {
	repo := &mockRepository{
		mapAreas: []*AffectedAreaMapItem{
			{
				RefID:              uuid.MustParse("11111111-1111-1111-1111-111111111111"),
				DisasterRefID:      uuid.MustParse("3f2a9c1e-7b4d-4e2a-9c1e-5d6f7a8b9c0d"),
				Geometry:           `{"type":"Polygon","coordinates":[[[91.7,26.1],[91.8,26.1],[91.8,26.2],[91.7,26.1]]]}`,
				Severity:           "high",
				VerificationStatus: StatusReported,
				ReportCount:        7,
			},
			{
				RefID:              uuid.MustParse("22222222-2222-2222-2222-222222222222"),
				DisasterRefID:      uuid.MustParse("3f2a9c1e-7b4d-4e2a-9c1e-5d6f7a8b9c0d"),
				Geometry:           `{"type":"Point","coordinates":[91.75,26.15]}`,
				Severity:           "low",
				VerificationStatus: StatusVerified,
				ReportCount:        1,
			},
		},
		mapMatching: 2,
	}
	router := setupMapRouter(repo)

	req := httptest.NewRequest(http.MethodGet, "/map/affected-areas?"+testMapQuery, nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Header().Get("Cache-Control"), "max-age=300")
	assert.NotEmpty(t, w.Header().Get("ETag"))

	assert.Equal(t,
		[]string{StatusReported, StatusInvestigating, StatusVerified, StatusDisputed},
		repo.mapStatuses, "resolved excluded by default")

	var env struct {
		Data []map[string]any `json:"data"`
		Meta struct {
			Returned  int   `json:"returned"`
			Matching  int64 `json:"matching"`
			Truncated bool  `json:"truncated"`
		} `json:"meta"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &env))
	require.Len(t, env.Data, 2)
	assert.Equal(t, 2, env.Meta.Returned)
	assert.Equal(t, int64(2), env.Meta.Matching)
	assert.False(t, env.Meta.Truncated)

	// Geometry must be a GeoJSON object, not a string.
	geom, ok := env.Data[0]["geometry"].(map[string]any)
	require.True(t, ok, "geometry should decode as an object, got %T", env.Data[0]["geometry"])
	assert.Equal(t, "Polygon", geom["type"])
	_, isPoint := env.Data[1]["geometry"].(map[string]any)["type"]
	assert.True(t, isPoint)

	for _, item := range env.Data {
		_, hasDescription := item["description"]
		assert.False(t, hasDescription, "free-text description must not be exposed publicly")
		_, hasLocation := item["location"]
		assert.False(t, hasLocation, "location label (possibly a copied text description) must not be exposed publicly")
	}
}

func TestListAffectedAreasMapValidation(t *testing.T) {
	router := setupMapRouter(&mockRepository{})

	// bbox is required.
	req := httptest.NewRequest(http.MethodGet, "/map/affected-areas?disaster_ref_id=3f2a9c1e-7b4d-4e2a-9c1e-5d6f7a8b9c0d&zoom=12", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)

	// Unknown status rejected.
	req = httptest.NewRequest(http.MethodGet, "/map/affected-areas?"+testMapQuery+"&status=closed", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestListAffectedAreasMapConditionalGet(t *testing.T) {
	repo := &mockRepository{
		mapAreas: []*AffectedAreaMapItem{
			{RefID: uuid.MustParse("11111111-1111-1111-1111-111111111111"), Geometry: `{"type":"Point","coordinates":[91.7,26.1]}`},
		},
		mapMatching: 1,
	}
	router := setupMapRouter(repo)

	first := httptest.NewRequest(http.MethodGet, "/map/affected-areas?"+testMapQuery, nil)
	w1 := httptest.NewRecorder()
	router.ServeHTTP(w1, first)
	require.Equal(t, http.StatusOK, w1.Code)
	etag := w1.Header().Get("ETag")
	require.NotEmpty(t, etag)
	assert.True(t, strings.HasPrefix(etag, "W/"), "map ETag must be weak, got %s", etag)

	second := httptest.NewRequest(http.MethodGet, "/map/affected-areas?"+testMapQuery, nil)
	second.Header.Set("If-None-Match", etag)
	w2 := httptest.NewRecorder()
	router.ServeHTTP(w2, second)

	assert.Equal(t, http.StatusNotModified, w2.Code)
	assert.Empty(t, w2.Body.Bytes())
}
