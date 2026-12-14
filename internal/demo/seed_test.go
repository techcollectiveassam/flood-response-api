package demo

import (
	"strings"
	"testing"
)

func TestFilterCellsUsesDistrictBounds(t *testing.T) {
	polygons := []Polygon{
		{Exterior: testRing(89.9, 26.2, 90.0, 26.3)},
		{Exterior: testRing(92.0, 26.2, 92.1, 26.3)},
		{Exterior: testRing(95.0, 27.0, 95.1, 27.1)},
	}
	districts := []District{
		{Name: "Barpeta", BBox: BBox{MinLon: 89.8, MinLat: 26.0, MaxLon: 91.0, MaxLat: 26.5}},
		{Name: "Dibrugarh", BBox: BBox{MinLon: 94.5, MinLat: 27.0, MaxLon: 95.5, MaxLat: 27.5}},
	}

	cells := filterCells(polygons, districts)
	if len(cells) != 2 {
		t.Fatalf("cells = %d, want 2", len(cells))
	}
	if cells[0].Exterior[0].Lon != 89.9 || cells[1].Exterior[0].Lon != 95.0 {
		t.Errorf("filterCells() returned the wrong polygons: %+v", cells)
	}
}

func TestSlugify(t *testing.T) {
	cases := map[string]string{
		"South Salmara Mankachar": "south-salmara-mankachar",
		"Kamrup Metropolitan":     "kamrup-metropolitan",
		"  --Baksa__":             "baksa",
		"":                        "unknown",
		"---":                     "unknown",
	}
	for input, want := range cases {
		if got := slugify(input); got != want {
			t.Errorf("slugify(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestFormatThousands(t *testing.T) {
	cases := map[float64]string{
		0:       "0",
		999:     "999",
		1000:    "1,000",
		1234567: "1,234,567",
		49.5:    "50",
	}
	for input, want := range cases {
		if got := formatThousands(input); got != want {
			t.Errorf("formatThousands(%g) = %q, want %q", input, got, want)
		}
	}
}

func TestShortSHA(t *testing.T) {
	if got := shortSHA("1234567890abcdef"); got != "1234567890ab" {
		t.Errorf("shortSHA() = %q", got)
	}
	if got := shortSHA("abc"); got != "abc" {
		t.Errorf("shortSHA(short) = %q", got)
	}
}

func TestReliefCategoryCodesMatchFrontend(t *testing.T) {
	frontendCodes := []string{"food", "water", "medical", "shelter", "boat", "other"}
	if len(reliefCategories) != len(frontendCodes) {
		t.Fatalf("relief categories = %d, want %d", len(reliefCategories), len(frontendCodes))
	}
	seen := make(map[string]bool, len(reliefCategories))
	for i, category := range reliefCategories {
		if category.Code != frontendCodes[i] {
			t.Errorf("category %d code = %q, want %q", i, category.Code, frontendCodes[i])
		}
		if seen[category.Code] {
			t.Errorf("duplicate category code %q", category.Code)
		}
		seen[category.Code] = true
		if strings.TrimSpace(category.Name) == "" || strings.TrimSpace(category.Description) == "" {
			t.Errorf("category %q has incomplete display fields", category.Code)
		}
	}
}
