package demo

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestBuildSyntheticPlanIsDeterministic(t *testing.T) {
	dataset, err := LoadDataset(DefaultDataset)
	if err != nil {
		t.Fatalf("LoadDataset() error = %v", err)
	}

	first, err := BuildSyntheticPlan(dataset, testAreas(dataset))
	if err != nil {
		t.Fatalf("BuildSyntheticPlan() error = %v", err)
	}
	second, err := BuildSyntheticPlan(dataset, testAreas(dataset))
	if err != nil {
		t.Fatalf("second BuildSyntheticPlan() error = %v", err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Error("BuildSyntheticPlan() is not deterministic")
	}
}

func TestBuildSyntheticPlanCountsAndRelationships(t *testing.T) {
	dataset, err := LoadDataset(DefaultDataset)
	if err != nil {
		t.Fatalf("LoadDataset() error = %v", err)
	}
	areas := testAreas(dataset)
	plan, err := BuildSyntheticPlan(dataset, areas)
	if err != nil {
		t.Fatalf("BuildSyntheticPlan() error = %v", err)
	}

	generation := dataset.Manifest.Generation
	if got := len(plan.ReportCounts); got != len(areas) {
		t.Fatalf("report counts = %d, want %d", got, len(areas))
	}
	totalReports := 0
	for i, count := range plan.ReportCounts {
		if count < generation.ReportsPerAreaMin || count > generation.ReportsPerAreaMax {
			t.Errorf("area %d reports = %d, want between %d and %d",
				i, count, generation.ReportsPerAreaMin, generation.ReportsPerAreaMax)
		}
		totalReports += count
	}
	if totalReports != len(plan.Reports) {
		t.Errorf("total reports = %d, plan has %d", totalReports, len(plan.Reports))
	}
	if got := len(plan.SOS); got < generation.SOSMin || got > generation.SOSMax {
		t.Errorf("SOS = %d, want between %d and %d", got, generation.SOSMin, generation.SOSMax)
	}
	if got := len(plan.Relief); got < generation.ReliefRequestsMin || got > generation.ReliefRequestsMax {
		t.Errorf("relief = %d, want between %d and %d", got, generation.ReliefRequestsMin, generation.ReliefRequestsMax)
	}

	endsAt := dataset.EndsAt()
	severities := map[string]bool{"low": true, "medium": true, "high": true, "critical": true}
	sources := map[string]bool{"gps": true, "place_search": true}
	urgencies := map[string]bool{"low": true, "medium": true, "high": true}
	reliefStatuses := map[string]bool{
		"pending": true, "acknowledged": true, "in_progress": true,
		"resolved": true, "rejected": true, "closed": true,
	}
	sosStatuses := map[string]bool{"reported": true, "active": true, "resolved": true, "cancelled": true}
	categories := map[string]bool{
		"food": true, "water": true, "medical": true,
		"shelter": true, "boat": true, "other": true,
	}

	reportOrdinals := make([]int, len(areas))
	for i, report := range plan.Reports {
		if report.AreaIndex < 0 || report.AreaIndex >= len(areas) {
			t.Fatalf("report %d area index = %d", i, report.AreaIndex)
		}
		area := areas[report.AreaIndex]
		if report.Location.Latitude == nil || report.Location.Longitude == nil {
			t.Fatalf("report %d has no coordinates", i)
		}
		if !containsPoint(area.Points, *report.Location.Longitude, *report.Location.Latitude) {
			t.Errorf("report %d location is outside sampled points", i)
		}
		ordinal := reportOrdinals[report.AreaIndex]
		reportOrdinals[report.AreaIndex]++
		wantID := DemoID(dataset.Manifest.Key, "affected_area_report", fmt.Sprintf("%s/%d", area.Key, ordinal))
		if report.RefID != wantID {
			t.Errorf("report %d ref_id = %s, want %s", i, report.RefID, wantID)
		}
		if !severities[report.Severity] {
			t.Errorf("report %d severity = %q", i, report.Severity)
		}
		if !sources[report.Location.Source] {
			t.Errorf("report %d source = %q", i, report.Location.Source)
		}
		if !strings.HasPrefix(report.Description, "[DEMO] ") {
			t.Errorf("report %d description = %q", i, report.Description)
		}
		if report.ReporterName == "" || report.ReporterMobile == "" || len(report.ReporterMobile) > 20 {
			t.Errorf("report %d has invalid reporter details", i)
		}
		if report.CreatedAt.Before(area.CreatedAt) || report.CreatedAt.After(endsAt) {
			t.Errorf("report %d timestamp %s is outside the window", i, report.CreatedAt)
		}
	}

	for i, sos := range plan.SOS {
		if sos.AreaIndex < 0 || sos.AreaIndex >= len(areas) {
			t.Fatalf("SOS %d area index = %d", i, sos.AreaIndex)
		}
		area := areas[sos.AreaIndex]
		if !containsPoint(area.Points, sos.Location.Lon, sos.Location.Lat) {
			t.Errorf("SOS %d location is outside sampled points", i)
		}
		if !sosStatuses[sos.Status] {
			t.Errorf("SOS %d status = %q", i, sos.Status)
		}
		if !strings.HasPrefix(sos.Message, "[DEMO] ") {
			t.Errorf("SOS %d message = %q", i, sos.Message)
		}
		if sos.CreatedAt.Before(area.CreatedAt) || sos.CreatedAt.After(endsAt) {
			t.Errorf("SOS %d timestamp %s is outside the window", i, sos.CreatedAt)
		}
		if sos.UpdatedAt.Before(sos.CreatedAt) || sos.UpdatedAt.After(endsAt) {
			t.Errorf("SOS %d updated timestamp %s is outside the window", i, sos.UpdatedAt)
		}
		if sos.ReportCount < 1 {
			t.Errorf("SOS %d report count = %d", i, sos.ReportCount)
		}
		wantID := DemoID(dataset.Manifest.Key, "sos_request", fmt.Sprintf("%s/%d", area.Key, i))
		if sos.TrackingID != wantID {
			t.Errorf("SOS %d tracking_id = %s, want %s", i, sos.TrackingID, wantID)
		}
	}

	for i, relief := range plan.Relief {
		if relief.AreaIndex < 0 || relief.AreaIndex >= len(areas) {
			t.Fatalf("relief %d area index = %d", i, relief.AreaIndex)
		}
		area := areas[relief.AreaIndex]
		if !containsPoint(area.Points, relief.Location.Lon, relief.Location.Lat) {
			t.Errorf("relief %d location is outside sampled points", i)
		}
		if !categories[relief.CategoryCode] {
			t.Errorf("relief %d category = %q", i, relief.CategoryCode)
		}
		if !urgencies[relief.Urgency] {
			t.Errorf("relief %d urgency = %q", i, relief.Urgency)
		}
		if !reliefStatuses[relief.Status] {
			t.Errorf("relief %d status = %q", i, relief.Status)
		}
		if relief.PeopleCount < 1 {
			t.Errorf("relief %d people count = %d", i, relief.PeopleCount)
		}
		if relief.Address == "" || relief.ContactMobile == "" || relief.RequesterName == "" {
			t.Errorf("relief %d has incomplete contact details", i)
		}
		if relief.CreatedAt.Before(area.CreatedAt) || relief.CreatedAt.After(endsAt) {
			t.Errorf("relief %d timestamp %s is outside the window", i, relief.CreatedAt)
		}
		if relief.UpdatedAt.Before(relief.CreatedAt) || relief.UpdatedAt.After(endsAt) {
			t.Errorf("relief %d updated timestamp %s is outside the window", i, relief.UpdatedAt)
		}
		wantID := DemoID(dataset.Manifest.Key, "relief_request", fmt.Sprintf("%s/%d", area.Key, i))
		if relief.RefID != wantID {
			t.Errorf("relief %d ref_id = %s, want %s", i, relief.RefID, wantID)
		}
	}
}

func TestBuildSyntheticPlanRequiresAreas(t *testing.T) {
	dataset, err := LoadDataset(DefaultDataset)
	if err != nil {
		t.Fatalf("LoadDataset() error = %v", err)
	}
	if _, err := BuildSyntheticPlan(dataset, nil); err == nil {
		t.Fatal("BuildSyntheticPlan(nil) error = nil, want an error")
	}

	areas := testAreas(dataset)
	areas[0].Points = nil
	if _, err := BuildSyntheticPlan(dataset, areas); err == nil {
		t.Fatal("BuildSyntheticPlan() error = nil, want an error for an area without points")
	}
}

func TestLowerSeverity(t *testing.T) {
	cases := map[string]string{
		"critical": "high",
		"high":     "medium",
		"medium":   "low",
		"low":      "low",
		"unknown":  "unknown",
	}
	for input, want := range cases {
		if got := lowerSeverity(input); got != want {
			t.Errorf("lowerSeverity(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestFakeMobileFormat(t *testing.T) {
	cases := map[int]string{
		0:      "12345 00001",
		1:      "12345 00001",
		99:     "12345 00099",
		99999:  "12345 99999",
		100000: "12345 00001",
	}
	for counter, want := range cases {
		mobile := fakeMobile(counter)
		if mobile != want {
			t.Errorf("fakeMobile(%d) = %q, want %q", counter, mobile, want)
		}
		if len(mobile) > 20 {
			t.Errorf("fakeMobile(%d) = %q, longer than 20 characters", counter, mobile)
		}
	}
}

func testAreas(dataset *Dataset) []AreaSeed {
	startsAt := dataset.StartsAt().Add(24 * time.Hour)
	return []AreaSeed{
		{
			Key:       "barpeta",
			District:  "Barpeta",
			RefID:     DemoID(dataset.Manifest.Key, "affected_area", "barpeta"),
			ID:        1,
			Hectares:  25000,
			Severity:  "critical",
			CreatedAt: startsAt,
			Points: []Point{
				{Lon: 90.9, Lat: 26.3},
				{Lon: 91.0, Lat: 26.4},
			},
		},
		{
			Key:       "dhubri",
			District:  "Dhubri",
			RefID:     DemoID(dataset.Manifest.Key, "affected_area", "dhubri"),
			ID:        2,
			Hectares:  20000,
			Severity:  "critical",
			CreatedAt: startsAt.Add(6 * time.Hour),
			Points: []Point{
				{Lon: 89.9, Lat: 26.0},
				{Lon: 90.0, Lat: 26.1},
			},
		},
	}
}

func containsPoint(points []Point, lon, lat float64) bool {
	for _, point := range points {
		if point.Lon == lon && point.Lat == lat {
			return true
		}
	}
	return false
}
