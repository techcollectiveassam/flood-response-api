package demo

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
)

type BBox struct {
	MinLon float64
	MinLat float64
	MaxLon float64
	MaxLat float64
}

func (b BBox) Valid() bool {
	return b.MinLon <= b.MaxLon && b.MinLat <= b.MaxLat
}

func (b BBox) Intersects(other BBox) bool {
	return !(other.MinLon > b.MaxLon ||
		other.MaxLon < b.MinLon ||
		other.MinLat > b.MaxLat ||
		other.MaxLat < b.MinLat)
}

func (b *BBox) extend(lon, lat float64) {
	if !b.Valid() && b.MinLon == 0 && b.MinLat == 0 && b.MaxLon == 0 && b.MaxLat == 0 {
		b.MinLon, b.MaxLon = lon, lon
		b.MinLat, b.MaxLat = lat, lat
		return
	}
	b.MinLon = math.Min(b.MinLon, lon)
	b.MinLat = math.Min(b.MinLat, lat)
	b.MaxLon = math.Max(b.MaxLon, lon)
	b.MaxLat = math.Max(b.MaxLat, lat)
}

type District struct {
	Name     string
	Geometry json.RawMessage
	BBox     BBox
}

type featureCollection struct {
	Type     string    `json:"type"`
	Features []feature `json:"features"`
}

type feature struct {
	Type       string         `json:"type"`
	Properties map[string]any `json:"properties"`
	Geometry   struct {
		Type        string          `json:"type"`
		Coordinates json.RawMessage `json:"coordinates"`
	} `json:"geometry"`
}

func ParseDistricts(data []byte) ([]District, error) {
	var collection featureCollection
	if err := json.Unmarshal(data, &collection); err != nil {
		return nil, fmt.Errorf("parse districts: %w", err)
	}
	if collection.Type != "FeatureCollection" {
		return nil, fmt.Errorf("districts must be a GeoJSON FeatureCollection")
	}
	if len(collection.Features) == 0 {
		return nil, fmt.Errorf("districts file has no features")
	}

	districts := make([]District, 0, len(collection.Features))
	seen := make(map[string]bool, len(collection.Features))
	for i, item := range collection.Features {
		name := districtName(item.Properties)
		if name == "" {
			return nil, fmt.Errorf("district feature %d has no district name", i)
		}
		if seen[name] {
			return nil, fmt.Errorf("duplicate district %q", name)
		}
		seen[name] = true

		bbox, err := geometryBBox(item.Geometry.Type, item.Geometry.Coordinates)
		if err != nil {
			return nil, fmt.Errorf("district %q: %w", name, err)
		}
		raw, err := json.Marshal(item.Geometry)
		if err != nil {
			return nil, fmt.Errorf("district %q: encode geometry: %w", name, err)
		}
		districts = append(districts, District{Name: name, Geometry: raw, BBox: bbox})
	}

	sort.Slice(districts, func(i, j int) bool { return districts[i].Name < districts[j].Name })
	return districts, nil
}

func districtName(properties map[string]any) string {
	for _, key := range []string{"district", "DISTRICT", "NAME_2", "name", "dtname"} {
		if value, ok := properties[key]; ok {
			if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	return ""
}

func geometryBBox(geometryType string, raw json.RawMessage) (BBox, error) {
	var bbox BBox
	seen := false
	add := func(lon, lat float64) error {
		if lon < -180 || lon > 180 || lat < -90 || lat > 90 {
			return fmt.Errorf("coordinate outside WGS84 bounds: %v,%v", lon, lat)
		}
		if !seen {
			bbox = BBox{MinLon: lon, MinLat: lat, MaxLon: lon, MaxLat: lat}
			seen = true
			return nil
		}
		bbox.extend(lon, lat)
		return nil
	}

	switch geometryType {
	case "Polygon":
		var rings [][][]float64
		if err := json.Unmarshal(raw, &rings); err != nil {
			return BBox{}, fmt.Errorf("parse polygon: %w", err)
		}
		for _, ring := range rings {
			if err := addRing(ring, add); err != nil {
				return BBox{}, err
			}
		}
	case "MultiPolygon":
		var polygons [][][][]float64
		if err := json.Unmarshal(raw, &polygons); err != nil {
			return BBox{}, fmt.Errorf("parse multipolygon: %w", err)
		}
		for _, rings := range polygons {
			for _, ring := range rings {
				if err := addRing(ring, add); err != nil {
					return BBox{}, err
				}
			}
		}
	default:
		return BBox{}, fmt.Errorf("unsupported geometry type %q", geometryType)
	}

	if !seen || !bbox.Valid() {
		return BBox{}, fmt.Errorf("geometry has no coordinates")
	}
	return bbox, nil
}

func addRing(ring [][]float64, add func(lon, lat float64) error) error {
	if len(ring) < 4 {
		return fmt.Errorf("polygon ring has fewer than 4 points")
	}
	for _, point := range ring {
		if len(point) < 2 {
			return fmt.Errorf("polygon point has fewer than 2 coordinates")
		}
		if err := add(point[0], point[1]); err != nil {
			return err
		}
	}
	first, last := ring[0], ring[len(ring)-1]
	if first[0] != last[0] || first[1] != last[1] {
		return fmt.Errorf("polygon ring is not closed")
	}
	return nil
}
