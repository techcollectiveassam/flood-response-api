package demo

import (
	"strings"
	"testing"
)

func TestParseDistricts(t *testing.T) {
	data := []byte(`{
		"type": "FeatureCollection",
		"features": [
			{
				"type": "Feature",
				"properties": {"district": "Zeta"},
				"geometry": {"type": "Polygon", "coordinates": [[[89, 25], [89, 26], [90, 26], [90, 25], [89, 25]]]}
			},
			{
				"type": "Feature",
				"properties": {"NAME_2": "Alpha"},
				"geometry": {"type": "MultiPolygon", "coordinates": [[[[91, 25], [91, 26], [92, 26], [92, 25], [91, 25]]]]}
			}
		]
	}`)

	districts, err := ParseDistricts(data)
	if err != nil {
		t.Fatalf("ParseDistricts() error = %v", err)
	}
	if len(districts) != 2 {
		t.Fatalf("districts = %d, want 2", len(districts))
	}
	if districts[0].Name != "Alpha" || districts[1].Name != "Zeta" {
		t.Errorf("districts are not sorted: %q, %q", districts[0].Name, districts[1].Name)
	}
	if got := districts[0].BBox; got != (BBox{MinLon: 91, MinLat: 25, MaxLon: 92, MaxLat: 26}) {
		t.Errorf("Alpha bbox = %+v", got)
	}
	if !strings.Contains(string(districts[0].Geometry), `"MultiPolygon"`) {
		t.Errorf("geometry was not preserved: %s", districts[0].Geometry)
	}
}

func TestEmbeddedDistrictsCoverAssam(t *testing.T) {
	dataset, err := LoadDataset(DefaultDataset)
	if err != nil {
		t.Fatalf("LoadDataset() error = %v", err)
	}

	if len(dataset.Districts) != 33 {
		t.Fatalf("districts = %d, want 33", len(dataset.Districts))
	}
	for _, district := range dataset.Districts {
		if district.Name == "" {
			t.Error("district has an empty name")
		}
		if !district.BBox.Valid() {
			t.Errorf("%s has an invalid bbox: %+v", district.Name, district.BBox)
		}
		if district.BBox.MinLon < 89 || district.BBox.MaxLon > 97 ||
			district.BBox.MinLat < 23 || district.BBox.MaxLat > 29 {
			t.Errorf("%s bbox is outside Assam: %+v", district.Name, district.BBox)
		}
	}
}

func TestParseDistrictsRejectsMalformedInput(t *testing.T) {
	tests := []struct {
		name string
		data string
		want string
	}{
		{"invalid JSON", `{`, "parse districts"},
		{"wrong collection type", `{"type":"Feature","features":[]}`, "FeatureCollection"},
		{"no features", `{"type":"FeatureCollection","features":[]}`, "no features"},
		{
			"missing name",
			`{"type":"FeatureCollection","features":[{"type":"Feature","properties":{},"geometry":{"type":"Polygon","coordinates":[[[89,25],[89,26],[90,26],[90,25],[89,25]]]}}]}`,
			"district name",
		},
		{
			"duplicate name",
			`{"type":"FeatureCollection","features":[
				{"type":"Feature","properties":{"district":"Barpeta"},"geometry":{"type":"Polygon","coordinates":[[[89,25],[89,26],[90,26],[90,25],[89,25]]]}},
				{"type":"Feature","properties":{"district":"Barpeta"},"geometry":{"type":"Polygon","coordinates":[[[91,25],[91,26],[92,26],[92,25],[91,25]]]}}
			]}`,
			"duplicate",
		},
		{
			"unsupported geometry",
			`{"type":"FeatureCollection","features":[{"type":"Feature","properties":{"district":"Barpeta"},"geometry":{"type":"Point","coordinates":[89,25]}}]}`,
			"unsupported geometry",
		},
		{
			"open ring",
			`{"type":"FeatureCollection","features":[{"type":"Feature","properties":{"district":"Barpeta"},"geometry":{"type":"Polygon","coordinates":[[[89,25],[89,26],[90,26],[90,25]]]}}]}`,
			"not closed",
		},
		{
			"short ring",
			`{"type":"FeatureCollection","features":[{"type":"Feature","properties":{"district":"Barpeta"},"geometry":{"type":"Polygon","coordinates":[[[89,25],[89,26],[90,25]]]}}]}`,
			"fewer than 4",
		},
		{
			"outside WGS84",
			`{"type":"FeatureCollection","features":[{"type":"Feature","properties":{"district":"Barpeta"},"geometry":{"type":"Polygon","coordinates":[[[200,25],[200,26],[201,26],[201,25],[200,25]]]}}]}`,
			"WGS84",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseDistricts([]byte(tc.data))
			if err == nil {
				t.Fatal("ParseDistricts() error = nil, want an error")
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.want)) {
				t.Errorf("ParseDistricts() error = %q, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestBBoxIntersects(t *testing.T) {
	bbox := BBox{MinLon: 0, MinLat: 0, MaxLon: 1, MaxLat: 1}
	cases := []struct {
		name  string
		other BBox
		want  bool
	}{
		{"overlap", BBox{MinLon: 0.5, MinLat: 0.5, MaxLon: 2, MaxLat: 2}, true},
		{"touching", BBox{MinLon: 1, MinLat: 1, MaxLon: 2, MaxLat: 2}, true},
		{"east", BBox{MinLon: 2, MinLat: 0, MaxLon: 3, MaxLat: 1}, false},
		{"south", BBox{MinLon: 0, MinLat: -2, MaxLon: 1, MaxLat: -1}, false},
		{"contains", BBox{MinLon: 0.25, MinLat: 0.25, MaxLon: 0.75, MaxLat: 0.75}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := bbox.Intersects(tc.other); got != tc.want {
				t.Errorf("Intersects(%+v) = %v, want %v", tc.other, got, tc.want)
			}
		})
	}
}
