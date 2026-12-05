package reliefrequest

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPointGeoJSON(t *testing.T) {
	t.Run("nil coordinates return empty string", func(t *testing.T) {
		assert.Empty(t, pointGeoJSON(nil, nil))
		assert.Empty(t, pointGeoJSON(float64Ptr(91.8), nil))
		assert.Empty(t, pointGeoJSON(nil, float64Ptr(26.29)))
	})

	t.Run("orders coordinates as longitude then latitude", func(t *testing.T) {
		got := pointGeoJSON(float64Ptr(91.8), float64Ptr(26.29))
		assert.JSONEq(t, `{"type":"Point","coordinates":[91.8,26.29]}`, got)
	})
}

func TestCoordinatesFromGeometry(t *testing.T) {
	t.Run("empty or invalid geometry returns nil coordinates", func(t *testing.T) {
		lat, lon := coordinatesFromGeometry(nil)
		assert.Nil(t, lat)
		assert.Nil(t, lon)

		lat, lon = coordinatesFromGeometry("not-json")
		assert.Nil(t, lat)
		assert.Nil(t, lon)

		lat, lon = coordinatesFromGeometry(`{"type":"Polygon","coordinates":[]}`)
		assert.Nil(t, lat)
		assert.Nil(t, lon)
	})

	t.Run("parses GeoJSON point into latitude and longitude", func(t *testing.T) {
		lat, lon := coordinatesFromGeometry(`{"type":"Point","coordinates":[91.8,26.29]}`)
		require.NotNil(t, lat)
		require.NotNil(t, lon)
		assert.Equal(t, 26.29, *lat)
		assert.Equal(t, 91.8, *lon)
	})
}
