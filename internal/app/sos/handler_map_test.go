package sos

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/map"
)

const testMapQuery = "disaster_ref_id=3f2a9c1e-7b4d-4e2a-9c1e-5d6f7a8b9c0d&bbox=91.5,25.9,92.1,26.3"

func setupMapRouter(repo *mockRepository) *gin.Engine {
	gin.SetMode(gin.TestMode)
	handler := NewHandler(NewService(repo, 100))
	router := gin.New()
	router.GET("/map/sos", handler.ListSOSMap)
	return router
}

type mapEnvelope struct {
	Data []map[string]any `json:"data"`
	Meta struct {
		Returned    int    `json:"returned"`
		Matching    int64  `json:"matching"`
		Truncated   bool   `json:"truncated"`
		GeneratedAt string `json:"generated_at"`
	} `json:"meta"`
}

func decodeMapEnvelope(t *testing.T, body []byte) mapEnvelope {
	t.Helper()
	var env mapEnvelope
	require.NoError(t, json.Unmarshal(body, &env))
	return env
}

func TestListSOSMapPoints(t *testing.T) {
	repo := &mockRepository{
		mapPoints: []*SOSMapPoint{
			{Latitude: 26.144, Longitude: 91.737, Status: StatusReported, ReportCount: 3, CreatedAt: time.Date(2026, 9, 14, 12, 0, 0, 0, time.UTC)},
		},
		mapMatching: 1,
	}
	router := setupMapRouter(repo)

	req := httptest.NewRequest(http.MethodGet, "/map/sos?"+testMapQuery+"&zoom=15", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Header().Get("Cache-Control"), "max-age=60")
	assert.NotEmpty(t, w.Header().Get("ETag"))
	assert.Equal(t, []string{StatusReported, StatusActive}, repo.mapStatuses, "default statuses")

	env := decodeMapEnvelope(t, w.Body.Bytes())
	assert.Equal(t, 1, env.Meta.Returned)
	assert.Equal(t, int64(1), env.Meta.Matching)
	assert.False(t, env.Meta.Truncated)
	require.Len(t, env.Data, 1)
	assert.Equal(t, "point", env.Data[0]["type"])
	assert.Equal(t, 26.144, env.Data[0]["latitude"])

	// No PII or precise-tracking fields may leak into the public payload.
	for _, forbidden := range []string{"reporter_mobile", "message", "tracking_id", "reporter"} {
		_, present := env.Data[0][forbidden]
		assert.False(t, present, "%s must not be exposed", forbidden)
	}
}

func TestListSOSMapClustersAtLowZoom(t *testing.T) {
	repo := &mockRepository{
		mapClusters: []*SOSMapCluster{{Count: 143, Latitude: 26.14, Longitude: 91.74}},
		mapMatching: 500,
	}
	router := setupMapRouter(repo)

	req := httptest.NewRequest(http.MethodGet, "/map/sos?"+testMapQuery+"&zoom=8&status=active", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, []string{StatusActive}, repo.mapStatuses)

	env := decodeMapEnvelope(t, w.Body.Bytes())
	assert.Equal(t, int64(500), env.Meta.Matching, "matching counts individual SOS behind clusters")
	require.Len(t, env.Data, 1)
	assert.Equal(t, "cluster", env.Data[0]["type"])
	assert.Equal(t, float64(143), env.Data[0]["count"])
}

func TestListSOSMapTruncatedAtCap(t *testing.T) {
	repo := &mockRepository{mapMatching: int64(mapapi.MaxFeatures + 500)}
	for i := 0; i <= mapapi.MaxFeatures; i++ { // repository returns cap+1 rows
		repo.mapPoints = append(repo.mapPoints, &SOSMapPoint{Latitude: 26.1, Longitude: 91.7, Status: StatusReported, CreatedAt: time.Unix(int64(i), 0).UTC()})
	}
	router := setupMapRouter(repo)

	req := httptest.NewRequest(http.MethodGet, "/map/sos?"+testMapQuery+"&zoom=15", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	env := decodeMapEnvelope(t, w.Body.Bytes())
	assert.Equal(t, mapapi.MaxFeatures, env.Meta.Returned)
	assert.True(t, env.Meta.Truncated)
}

func TestListSOSMapConditionalGet(t *testing.T) {
	repo := &mockRepository{
		mapPoints:   []*SOSMapPoint{{Latitude: 26.144, Longitude: 91.737, Status: StatusReported}},
		mapMatching: 1,
	}
	router := setupMapRouter(repo)

	first := httptest.NewRequest(http.MethodGet, "/map/sos?"+testMapQuery+"&zoom=15", nil)
	w1 := httptest.NewRecorder()
	router.ServeHTTP(w1, first)
	require.Equal(t, http.StatusOK, w1.Code)
	etag := w1.Header().Get("ETag")
	require.NotEmpty(t, etag)
	assert.True(t, strings.HasPrefix(etag, "W/"), "map ETag must be weak, got %s", etag)

	second := httptest.NewRequest(http.MethodGet, "/map/sos?"+testMapQuery+"&zoom=15", nil)
	second.Header.Set("If-None-Match", etag)
	w2 := httptest.NewRecorder()
	router.ServeHTTP(w2, second)

	assert.Equal(t, http.StatusNotModified, w2.Code)
	assert.Empty(t, w2.Body.Bytes())
	assert.Equal(t, etag, w2.Header().Get("ETag"))
}

func TestListSOSMapValidation(t *testing.T) {
	cases := []struct {
		name  string
		query string
	}{
		{"missing bbox", "disaster_ref_id=3f2a9c1e-7b4d-4e2a-9c1e-5d6f7a8b9c0d&zoom=15"},
		{"missing zoom", testMapQuery},
		{"invalid status", testMapQuery + "&zoom=15&status=pending"},
		{"invalid disaster_ref_id", "disaster_ref_id=nope&bbox=91,25,92,26&zoom=15"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			router := setupMapRouter(&mockRepository{})
			req := httptest.NewRequest(http.MethodGet, "/map/sos?"+tc.query, nil)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		})
	}
}

func TestListSOSMapDisasterNotFound(t *testing.T) {
	repo := &mockRepository{resolveErr: ErrDisasterNotFound}
	router := setupMapRouter(repo)

	req := httptest.NewRequest(http.MethodGet, "/map/sos?"+testMapQuery+"&zoom=15", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.True(t, strings.Contains(w.Body.String(), "disaster_not_found"), fmt.Sprintf("body: %s", w.Body.String()))
}

func TestListSOSMapEmptyResultIsJSONArray(t *testing.T) {
	router := setupMapRouter(&mockRepository{})

	req := httptest.NewRequest(http.MethodGet, "/map/sos?"+testMapQuery+"&zoom=15", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"data":[]`, "empty results must marshal as [], not null")
	env := decodeMapEnvelope(t, w.Body.Bytes())
	assert.Equal(t, 0, env.Meta.Returned)
	assert.Equal(t, int64(0), env.Meta.Matching)
}
