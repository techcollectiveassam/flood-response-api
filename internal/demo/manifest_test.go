package demo

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEmbeddedDatasetLoads(t *testing.T) {
	dataset, err := LoadDataset(DefaultDataset)
	if err != nil {
		t.Fatalf("LoadDataset() error = %v", err)
	}

	if dataset.Manifest.Key != "assam-2022" {
		t.Errorf("key = %q, want assam-2022", dataset.Manifest.Key)
	}
	if dataset.Manifest.Version == "" {
		t.Error("version is empty")
	}
	if got := len(dataset.Districts); got != 33 {
		t.Errorf("districts = %d, want 33", got)
	}
	if got := len(dataset.Places); got < 10 {
		t.Errorf("places = %d, want at least 10", got)
	}
	if len(dataset.SeedSHA256) != 64 {
		t.Errorf("seed hash length = %d, want 64", len(dataset.SeedSHA256))
	}
	if !strings.HasPrefix(dataset.Manifest.Disaster.Name, "[DEMO]") {
		t.Errorf("disaster name = %q, want a [DEMO] prefix", dataset.Manifest.Disaster.Name)
	}
	if dataset.Manifest.Disaster.Status != "resolved" {
		t.Errorf("disaster status = %q, want resolved", dataset.Manifest.Disaster.Status)
	}
	if !dataset.EndsAt().After(dataset.StartsAt()) {
		t.Errorf("disaster window is invalid: %s to %s", dataset.StartsAt(), dataset.EndsAt())
	}

	place := dataset.PlaceForDistrict("Barpeta")
	if place.Name == "" || place.District != "Barpeta" {
		t.Errorf("PlaceForDistrict(Barpeta) = %+v, want a Barpeta place", place)
	}
	fallback := dataset.PlaceForDistrict("Not A District")
	if fallback.Name != "Not A District" {
		t.Errorf("PlaceForDistrict fallback = %+v", fallback)
	}
}

func TestEmbeddedDatasetSeverityThresholds(t *testing.T) {
	dataset, err := LoadDataset(DefaultDataset)
	if err != nil {
		t.Fatalf("LoadDataset() error = %v", err)
	}

	cases := []struct {
		hectares float64
		want     string
	}{
		{dataset.Manifest.SeverityThresholds.CriticalHectares + 1, "critical"},
		{dataset.Manifest.SeverityThresholds.HighHectares, "high"},
		{dataset.Manifest.SeverityThresholds.MediumHectares, "medium"},
		{dataset.Manifest.SeverityThresholds.MediumHectares - 1, "low"},
	}
	for _, tc := range cases {
		if got := dataset.Manifest.SeverityFor(tc.hectares); got != tc.want {
			t.Errorf("SeverityFor(%g) = %q, want %q", tc.hectares, got, tc.want)
		}
	}
}

func TestLoadDatasetRejectsInvalidKeys(t *testing.T) {
	for _, key := range []string{"", "../assam-2022", "Assam-2022", "assam 2022", "assam/2022"} {
		if _, err := LoadDataset(key); err == nil {
			t.Errorf("LoadDataset(%q) error = nil, want an error", key)
		}
	}
}

func TestManifestValidation(t *testing.T) {
	dataset, err := LoadDataset(DefaultDataset)
	if err != nil {
		t.Fatalf("LoadDataset() error = %v", err)
	}

	tests := []struct {
		name   string
		mutate func(*Manifest)
		want   string
	}{
		{"invalid key", func(m *Manifest) { m.Key = "Bad Key" }, "key"},
		{"missing version", func(m *Manifest) { m.Version = " " }, "version"},
		{"not demo", func(m *Manifest) { m.Disaster.Name = "Assam Floods" }, "[DEMO]"},
		{"wrong type", func(m *Manifest) { m.Disaster.Type = "earthquake" }, "type"},
		{"active disaster", func(m *Manifest) { m.Disaster.Status = "active" }, "resolved"},
		{"bad start", func(m *Manifest) { m.Disaster.StartsAt = "May 2022" }, "starts_at"},
		{"bad end", func(m *Manifest) { m.Disaster.EndsAt = "July 2022" }, "ends_at"},
		{"empty window", func(m *Manifest) { m.Disaster.EndsAt = m.Disaster.StartsAt }, "ends_at"},
		{"bad source URL", func(m *Manifest) { m.Source.URL = "humdata.org/flood.zip" }, "source.url"},
		{"bad checksum", func(m *Manifest) { m.Source.SHA256 = "abc" }, "sha256"},
		{"bad format", func(m *Manifest) { m.Source.Format = "geojson" }, "format"},
		{"bad max bytes", func(m *Manifest) { m.Source.MaxBytes = 0 }, "max_bytes"},
		{"bad min area", func(m *Manifest) { m.MinAreaHectares = 0 }, "min_area_hectares"},
		{"bad max areas", func(m *Manifest) { m.MaxAffectedAreas = 51 }, "max_affected_areas"},
		{"bad thresholds", func(m *Manifest) {
			m.SeverityThresholds.CriticalHectares = 1
			m.SeverityThresholds.HighHectares = 2
		}, "severity thresholds"},
		{"bad report range", func(m *Manifest) {
			m.Generation.ReportsPerAreaMin = 4
			m.Generation.ReportsPerAreaMax = 2
		}, "reports_per_area"},
		{"bad SOS range", func(m *Manifest) {
			m.Generation.SOSMin = 4
			m.Generation.SOSMax = 2
		}, "sos_min"},
		{"bad relief range", func(m *Manifest) {
			m.Generation.ReliefRequestsMin = 4
			m.Generation.ReliefRequestsMax = 2
		}, "relief_requests"},
		{"bad point count", func(m *Manifest) { m.Generation.PointsPerArea = 501 }, "points_per_area"},
		{"no attribution", func(m *Manifest) { m.Attribution = nil }, "attribution"},
		{"attribution without license", func(m *Manifest) {
			m.Attribution = []Attribution{{Name: "Source"}}
		}, "attribution"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			manifest := dataset.Manifest
			tc.mutate(&manifest)
			err := manifest.Validate()
			if err == nil {
				t.Fatal("Validate() error = nil, want an error")
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.want)) {
				t.Errorf("Validate() error = %q, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestParseManifestRejectsUnknownFields(t *testing.T) {
	dataset, err := LoadDataset(DefaultDataset)
	if err != nil {
		t.Fatalf("LoadDataset() error = %v", err)
	}

	var raw map[string]any
	if err := json.Unmarshal(dataset.ManifestRaw, &raw); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	raw["unexpected_field"] = true
	modified, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}

	if _, err := ParseManifest(modified); err == nil {
		t.Fatal("ParseManifest() error = nil, want an error for unknown fields")
	}
}

func TestSeedSHA256IsStable(t *testing.T) {
	dataset, err := LoadDataset(DefaultDataset)
	if err != nil {
		t.Fatalf("LoadDataset() error = %v", err)
	}

	first := seedSHA256(dataset.ManifestRaw, dataset.DistrictsRaw, dataset.PlacesRaw)
	second := seedSHA256(dataset.ManifestRaw, dataset.DistrictsRaw, dataset.PlacesRaw)
	if first != second {
		t.Errorf("seed hash is not stable: %s != %s", first, second)
	}
	if first != dataset.SeedSHA256 {
		t.Errorf("seed hash = %s, dataset reports %s", first, dataset.SeedSHA256)
	}

	changed := seedSHA256(append(dataset.ManifestRaw, '\n'), dataset.DistrictsRaw, dataset.PlacesRaw)
	if changed == first {
		t.Error("seed hash did not change when the manifest changed")
	}
}
