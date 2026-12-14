package demo

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"
	"time"
)

// The demo data files are embedded so the command works from the app
// container without any extra volume mounts. Only the external flood source
// is downloaded at runtime.
//
//go:embed datasets
var datasetsFS embed.FS

const DefaultDataset = "assam-2022"

// Manifest describes one demo dataset. Adding a new dataset means adding a
// directory under datasets/ with a manifest plus its local reference files;
// the seed logic stays the same.
type Manifest struct {
	Key                string             `json:"key"`
	Version            string             `json:"version"`
	Disaster           DisasterSpec       `json:"disaster"`
	Source             SourceSpec         `json:"source"`
	DistrictsFile      string             `json:"districts_file"`
	PlacesFile         string             `json:"places_file"`
	MinAreaHectares    float64            `json:"min_area_hectares"`
	MaxAffectedAreas   int                `json:"max_affected_areas"`
	SeverityThresholds SeverityThresholds `json:"severity_thresholds"`
	Generation         GenerationSpec     `json:"generation"`
	Attribution        []Attribution      `json:"attribution"`
}

type DisasterSpec struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Type        string `json:"type"`
	Status      string `json:"status"`
	StartsAt    string `json:"starts_at"`
	EndsAt      string `json:"ends_at"`
}

type SourceSpec struct {
	URL      string `json:"url"`
	SHA256   string `json:"sha256"`
	Format   string `json:"format"`
	MaxBytes int64  `json:"max_bytes"`
}

type SeverityThresholds struct {
	CriticalHectares float64 `json:"critical_hectares"`
	HighHectares     float64 `json:"high_hectares"`
	MediumHectares   float64 `json:"medium_hectares"`
}

type GenerationSpec struct {
	Seed              int64 `json:"seed"`
	ReportsPerAreaMin int   `json:"reports_per_area_min"`
	ReportsPerAreaMax int   `json:"reports_per_area_max"`
	SOSMin            int   `json:"sos_min"`
	SOSMax            int   `json:"sos_max"`
	ReliefRequestsMin int   `json:"relief_requests_min"`
	ReliefRequestsMax int   `json:"relief_requests_max"`
	PointsPerArea     int   `json:"points_per_area"`
}

type Attribution struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	License string `json:"license"`
}

type Dataset struct {
	Manifest     Manifest
	Districts    []District
	Places       []Place
	ManifestRaw  []byte
	DistrictsRaw []byte
	PlacesRaw    []byte
	SeedSHA256   string
}

func (d *Dataset) StartsAt() time.Time {
	t, _ := time.Parse(time.RFC3339, d.Manifest.Disaster.StartsAt)
	return t
}

func (d *Dataset) EndsAt() time.Time {
	t, _ := time.Parse(time.RFC3339, d.Manifest.Disaster.EndsAt)
	return t
}

// PlaceForDistrict returns a town for the district, falling back to the
// district name when the places file has no entry.
func (d *Dataset) PlaceForDistrict(district string) Place {
	for _, place := range d.Places {
		if place.District == district {
			return place
		}
	}
	return Place{Name: district, District: district}
}

func LoadDataset(key string) (*Dataset, error) {
	if !validDatasetKey(key) {
		return nil, fmt.Errorf("invalid dataset key %q", key)
	}

	base := path.Join("datasets", key)
	manifestRaw, err := datasetsFS.ReadFile(path.Join(base, "manifest.json"))
	if err != nil {
		return nil, fmt.Errorf("read manifest for dataset %q: %w", key, err)
	}

	manifest, err := ParseManifest(manifestRaw)
	if err != nil {
		return nil, fmt.Errorf("dataset %q: %w", key, err)
	}
	if manifest.Key != key {
		return nil, fmt.Errorf("dataset %q: manifest key is %q", key, manifest.Key)
	}
	if err := validateRelativeFile(manifest.DistrictsFile); err != nil {
		return nil, fmt.Errorf("dataset %q: districts_file: %w", key, err)
	}
	if err := validateRelativeFile(manifest.PlacesFile); err != nil {
		return nil, fmt.Errorf("dataset %q: places_file: %w", key, err)
	}

	districtsRaw, err := datasetsFS.ReadFile(path.Join(base, manifest.DistrictsFile))
	if err != nil {
		return nil, fmt.Errorf("dataset %q: read districts: %w", key, err)
	}
	districts, err := ParseDistricts(districtsRaw)
	if err != nil {
		return nil, fmt.Errorf("dataset %q: %w", key, err)
	}

	placesRaw, err := datasetsFS.ReadFile(path.Join(base, manifest.PlacesFile))
	if err != nil {
		return nil, fmt.Errorf("dataset %q: read places: %w", key, err)
	}
	places, err := ParsePlaces(placesRaw)
	if err != nil {
		return nil, fmt.Errorf("dataset %q: %w", key, err)
	}
	if err := validatePlaces(places, districts); err != nil {
		return nil, fmt.Errorf("dataset %q: %w", key, err)
	}

	return &Dataset{
		Manifest:     *manifest,
		Districts:    districts,
		Places:       places,
		ManifestRaw:  manifestRaw,
		DistrictsRaw: districtsRaw,
		PlacesRaw:    placesRaw,
		SeedSHA256:   seedSHA256(manifestRaw, districtsRaw, placesRaw),
	}, nil
}

func ParseManifest(data []byte) (*Manifest, error) {
	var manifest Manifest
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return nil, fmt.Errorf("parse manifest: %w", err)
	}
	if err := manifest.Validate(); err != nil {
		return nil, err
	}
	return &manifest, nil
}

func (m *Manifest) Validate() error {
	if !validDatasetKey(m.Key) {
		return fmt.Errorf("key must contain only letters, numbers, dashes and underscores")
	}
	if strings.TrimSpace(m.Version) == "" {
		return fmt.Errorf("version is required")
	}
	if strings.TrimSpace(m.Disaster.Name) == "" {
		return fmt.Errorf("disaster.name is required")
	}
	if !strings.HasPrefix(m.Disaster.Name, "[DEMO]") {
		return fmt.Errorf("disaster.name must start with [DEMO]")
	}
	if m.Disaster.Type != "flood" {
		return fmt.Errorf("disaster.type must be flood")
	}
	if m.Disaster.Status != "resolved" {
		return fmt.Errorf("disaster.status must be resolved; demo data must not create an active incident")
	}
	startsAt, err := time.Parse(time.RFC3339, m.Disaster.StartsAt)
	if err != nil {
		return fmt.Errorf("disaster.starts_at must be RFC3339: %w", err)
	}
	endsAt, err := time.Parse(time.RFC3339, m.Disaster.EndsAt)
	if err != nil {
		return fmt.Errorf("disaster.ends_at must be RFC3339: %w", err)
	}
	if !endsAt.After(startsAt) {
		return fmt.Errorf("disaster.ends_at must be after starts_at")
	}

	if _, err := url.ParseRequestURI(m.Source.URL); err != nil {
		return fmt.Errorf("source.url is invalid: %w", err)
	}
	if !validSHA256(m.Source.SHA256) {
		return fmt.Errorf("source.sha256 must be a 64 character hex SHA-256")
	}
	if m.Source.Format != "zip" {
		return fmt.Errorf("source.format must be zip")
	}
	if m.Source.MaxBytes <= 0 {
		return fmt.Errorf("source.max_bytes must be positive")
	}
	if m.MinAreaHectares <= 0 {
		return fmt.Errorf("min_area_hectares must be positive")
	}
	if m.MaxAffectedAreas <= 0 || m.MaxAffectedAreas > 50 {
		return fmt.Errorf("max_affected_areas must be between 1 and 50")
	}
	thresholds := m.SeverityThresholds
	if thresholds.CriticalHectares <= 0 || thresholds.HighHectares <= 0 || thresholds.MediumHectares <= 0 {
		return fmt.Errorf("severity thresholds must be positive")
	}
	if thresholds.CriticalHectares < thresholds.HighHectares ||
		thresholds.HighHectares < thresholds.MediumHectares {
		return fmt.Errorf("severity thresholds must satisfy critical >= high >= medium")
	}

	generation := m.Generation
	if generation.ReportsPerAreaMin < 1 ||
		generation.ReportsPerAreaMax < generation.ReportsPerAreaMin {
		return fmt.Errorf("reports_per_area_min/max are invalid")
	}
	if generation.SOSMin < 1 || generation.SOSMax < generation.SOSMin {
		return fmt.Errorf("sos_min/max are invalid")
	}
	if generation.ReliefRequestsMin < 1 || generation.ReliefRequestsMax < generation.ReliefRequestsMin {
		return fmt.Errorf("relief_requests_min/max are invalid")
	}
	if generation.PointsPerArea < 1 || generation.PointsPerArea > 500 {
		return fmt.Errorf("points_per_area must be between 1 and 500")
	}
	if len(m.Attribution) == 0 {
		return fmt.Errorf("at least one attribution entry is required")
	}
	for _, attribution := range m.Attribution {
		if strings.TrimSpace(attribution.Name) == "" || strings.TrimSpace(attribution.License) == "" {
			return fmt.Errorf("attribution entries require a name and license")
		}
	}
	return nil
}

func (m *Manifest) SeverityFor(hectares float64) string {
	switch {
	case hectares >= m.SeverityThresholds.CriticalHectares:
		return "critical"
	case hectares >= m.SeverityThresholds.HighHectares:
		return "high"
	case hectares >= m.SeverityThresholds.MediumHectares:
		return "medium"
	default:
		return "low"
	}
}

func seedSHA256(manifestRaw, districtsRaw, placesRaw []byte) string {
	hash := sha256.New()
	_, _ = io.WriteString(hash, "demo-seed-v1\x00")
	_, _ = hash.Write(manifestRaw)
	_, _ = io.WriteString(hash, "\x00")
	_, _ = hash.Write(districtsRaw)
	_, _ = io.WriteString(hash, "\x00")
	_, _ = hash.Write(placesRaw)
	return hex.EncodeToString(hash.Sum(nil))
}

func validDatasetKey(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return true
}

func validSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, r := range value {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') {
			continue
		}
		return false
	}
	return true
}

func validateRelativeFile(value string) error {
	if value == "" {
		return fmt.Errorf("file name is required")
	}
	if strings.ContainsAny(value, `/\`) || value == "." || value == ".." {
		return fmt.Errorf("file name must not contain a path")
	}
	return nil
}
