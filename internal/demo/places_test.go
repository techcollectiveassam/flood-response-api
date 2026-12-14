package demo

import (
	"strings"
	"testing"
)

func TestParsePlaces(t *testing.T) {
	data := []byte(`{
		"source": "test",
		"places": [
			{"name": "Barpeta", "district": "Barpeta", "latitude": 26.32, "longitude": 91.0},
			{"name": "Howli", "district": "Barpeta", "latitude": 26.4, "longitude": 90.9}
		]
	}`)

	places, err := ParsePlaces(data)
	if err != nil {
		t.Fatalf("ParsePlaces() error = %v", err)
	}
	if len(places) != 2 {
		t.Fatalf("places = %d, want 2", len(places))
	}
	if places[0].Name != "Barpeta" || places[1].Name != "Howli" {
		t.Errorf("places = %+v", places)
	}
}

func TestEmbeddedPlacesReferenceKnownDistricts(t *testing.T) {
	dataset, err := LoadDataset(DefaultDataset)
	if err != nil {
		t.Fatalf("LoadDataset() error = %v", err)
	}
	if len(dataset.Places) < 10 {
		t.Errorf("places = %d, want at least 10", len(dataset.Places))
	}
}

func TestParsePlacesRejectsMalformedInput(t *testing.T) {
	tests := []struct {
		name string
		data string
		want string
	}{
		{"invalid JSON", `{`, "parse places"},
		{"empty", `{"places":[]}`, "empty"},
		{
			"missing name",
			`{"places":[{"district":"Barpeta","latitude":26,"longitude":91}]}`,
			"name and district",
		},
		{
			"missing district",
			`{"places":[{"name":"Barpeta","latitude":26,"longitude":91}]}`,
			"name and district",
		},
		{
			"invalid latitude",
			`{"places":[{"name":"Barpeta","district":"Barpeta","latitude":91,"longitude":91}]}`,
			"invalid coordinates",
		},
		{
			"invalid longitude",
			`{"places":[{"name":"Barpeta","district":"Barpeta","latitude":26,"longitude":191}]}`,
			"invalid coordinates",
		},
		{
			"duplicate",
			`{"places":[
				{"name":"Barpeta","district":"Barpeta","latitude":26,"longitude":91},
				{"name":"Barpeta","district":"Barpeta","latitude":26.1,"longitude":91.1}
			]}`,
			"duplicate",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParsePlaces([]byte(tc.data))
			if err == nil {
				t.Fatal("ParsePlaces() error = nil, want an error")
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.want)) {
				t.Errorf("ParsePlaces() error = %q, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestValidatePlacesRejectsUnknownDistrict(t *testing.T) {
	districts := []District{{Name: "Barpeta"}}
	places := []Place{{Name: "Howli", District: "Barpeta"}}
	if err := validatePlaces(places, districts); err != nil {
		t.Fatalf("validatePlaces() error = %v", err)
	}

	places = append(places, Place{Name: "Nowhere", District: "Atlantis"})
	err := validatePlaces(places, districts)
	if err == nil {
		t.Fatal("validatePlaces() error = nil, want an error")
	}
	if !strings.Contains(err.Error(), "unknown district") {
		t.Errorf("validatePlaces() error = %q, want unknown district", err)
	}
}
