package mapapi

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
)

var (
	testDefaults = []string{"reported", "active"}
	testAllowed  = []string{"reported", "active", "resolved"}
	testRefID    = uuid.MustParse("3f2a9c1e-7b4d-4e2a-9c1e-5d6f7a8b9c0d")
)

func TestParseValid(t *testing.T) {
	p, err := Parse(testRefID.String(), "91.5,25.9,92.1,26.3", "12", "reported, resolved,reported", testDefaults, testAllowed)
	require.NoError(t, err)

	assert.Equal(t, testRefID, p.DisasterRefID)
	assert.Equal(t, BBox{MinLng: 91.5, MinLat: 25.9, MaxLng: 92.1, MaxLat: 26.3}, p.BBox)
	assert.Equal(t, 12, p.Zoom)
	assert.Equal(t, []string{"reported", "resolved"}, p.Statuses, "duplicates removed, order kept")
	assert.False(t, p.Clustered(), "zoom 12 is individual points")
}

func TestParseDefaultsAndClustering(t *testing.T) {
	p, err := Parse(testRefID.String(), "91.5,25.9,92.1,26.3", "5", "", testDefaults, testAllowed)
	require.NoError(t, err)

	assert.Equal(t, testDefaults, p.Statuses)
	assert.True(t, p.Clustered(), "zoom 5 is clustered")
}

func TestParseInvalid(t *testing.T) {
	cases := []struct {
		name   string
		refID  string
		bbox   string
		zoom   string
		status string
	}{
		{name: "missing disaster_ref_id", refID: "", bbox: "91,25,92,26", zoom: "10"},
		{name: "invalid disaster_ref_id", refID: "abc", bbox: "91,25,92,26", zoom: "10"},
		{name: "missing bbox", refID: testRefID.String(), bbox: "", zoom: "10"},
		{name: "bbox too few parts", refID: testRefID.String(), bbox: "91,25,92", zoom: "10"},
		{name: "bbox non-numeric", refID: testRefID.String(), bbox: "91,25,x,26", zoom: "10"},
		{name: "bbox NaN", refID: testRefID.String(), bbox: "91,25,NaN,26", zoom: "10"},
		{name: "bbox latitude out of range", refID: testRefID.String(), bbox: "91,25,92,91", zoom: "10"},
		{name: "bbox longitude out of range", refID: testRefID.String(), bbox: "-181,25,92,26", zoom: "10"},
		{name: "bbox min greater than max", refID: testRefID.String(), bbox: "92,25,91,26", zoom: "10"},
		{name: "missing zoom", refID: testRefID.String(), bbox: "91,25,92,26", zoom: ""},
		{name: "zoom not a number", refID: testRefID.String(), bbox: "91,25,92,26", zoom: "high"},
		{name: "zoom negative", refID: testRefID.String(), bbox: "91,25,92,26", zoom: "-1"},
		{name: "zoom too large", refID: testRefID.String(), bbox: "91,25,92,26", zoom: "23"},
		{name: "unknown status", refID: testRefID.String(), bbox: "91,25,92,26", zoom: "10", status: "pending"},
		{name: "empty status token", refID: testRefID.String(), bbox: "91,25,92,26", zoom: "10", status: "reported,,active"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(tc.refID, tc.bbox, tc.zoom, tc.status, testDefaults, testAllowed)
			require.Error(t, err)
			assert.Equal(t, 400, apperror.HTTPStatus(err))
		})
	}
}

func TestCellSizeAndToleranceDecreaseWithZoom(t *testing.T) {
	assert.Greater(t, CellSize(5), CellSize(12))
	assert.Greater(t, SimplifyTolerance(5), SimplifyTolerance(12))
	assert.Greater(t, SimplifyTolerance(12), 0.0)
}
