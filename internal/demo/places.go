package demo

import (
	"encoding/json"
	"fmt"
	"strings"
)

type Place struct {
	Name      string  `json:"name"`
	District  string  `json:"district"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type placesFile struct {
	Source string  `json:"source"`
	Places []Place `json:"places"`
}

func ParsePlaces(data []byte) ([]Place, error) {
	var file placesFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("parse places: %w", err)
	}
	if len(file.Places) == 0 {
		return nil, fmt.Errorf("places file is empty")
	}

	seen := make(map[string]bool, len(file.Places))
	for i, place := range file.Places {
		if strings.TrimSpace(place.Name) == "" || strings.TrimSpace(place.District) == "" {
			return nil, fmt.Errorf("place %d requires a name and district", i)
		}
		if place.Latitude < -90 || place.Latitude > 90 || place.Longitude < -180 || place.Longitude > 180 {
			return nil, fmt.Errorf("place %q has invalid coordinates", place.Name)
		}
		key := place.Name + "\x00" + place.District
		if seen[key] {
			return nil, fmt.Errorf("duplicate place %q in %q", place.Name, place.District)
		}
		seen[key] = true
	}
	return file.Places, nil
}

func validatePlaces(places []Place, districts []District) error {
	known := make(map[string]bool, len(districts))
	for _, district := range districts {
		known[district.Name] = true
	}
	for _, place := range places {
		if !known[place.District] {
			return fmt.Errorf("place %q refers to unknown district %q", place.Name, place.District)
		}
	}
	return nil
}
