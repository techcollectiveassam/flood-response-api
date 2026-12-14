package demo

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestSummaryPrint(t *testing.T) {
	summary := &Summary{
		DatasetKey:     "assam-2022",
		DatasetVersion: "2022.06.21-eos-rs-v1",
		DisasterName:   "[DEMO] Assam Floods 2022",
		DisasterRefID:  "fccc7a44-d21a-58e6-9b99-420933795234",
		StartsAt:       time.Date(2022, 5, 13, 0, 0, 0, 0, time.UTC),
		EndsAt:         time.Date(2022, 7, 15, 23, 59, 59, 0, time.UTC),
		SourceURL:      "https://example.com/source.zip",
		SourceSHA:      strings.Repeat("a", 64),
		SeedSHA:        strings.Repeat("b", 64),
		Counts: Counts{
			Areas:          9,
			Reports:        31,
			SOS:            30,
			Relief:         35,
			Categories:     6,
			CommandCenters: 1,
		},
		ResetCounts: ResetCounts{
			"sos_request":   30,
			"affected_area": 9,
			"zero":          0,
		},
	}

	var buffer bytes.Buffer
	summary.Print(&buffer)
	output := buffer.String()

	checks := []string{
		"demo setup complete",
		"disaster ref_id: fccc7a44-d21a-58e6-9b99-420933795234",
		"affected areas: 9",
		"affected-area reports: 31",
		"SOS requests: 30",
		"relief requests: 35",
		"relief categories: 6",
		"command centers: 1",
		"https://example.com/source.zip",
		"seed sha256: " + strings.Repeat("b", 64),
		"VITE_DISASTER_REF_ID",
	}
	for _, check := range checks {
		if !strings.Contains(output, check) {
			t.Errorf("Print() output does not contain %q:\n%s", check, output)
		}
	}

	affectedIndex := strings.Index(output, "  affected_area: 9")
	sosIndex := strings.Index(output, "  sos_request: 30")
	if affectedIndex == -1 || sosIndex == -1 {
		t.Fatal("Print() did not report reset counts")
	}
	if affectedIndex > sosIndex {
		t.Errorf("reset counts are not sorted:\n%s", output)
	}
	if strings.Contains(output, "zero") {
		t.Errorf("Print() reported a zero reset count:\n%s", output)
	}
}

func TestPrintRemoval(t *testing.T) {
	counts := ResetCounts{
		"sos_request":   30,
		"affected_area": 9,
		"zero":          0,
	}

	var buffer bytes.Buffer
	printRemoval(&buffer, "assam-2022", counts)
	output := buffer.String()

	checks := []string{
		"removed demo data for assam-2022",
		"  affected_area: 9",
		"  sos_request: 30",
		"non-demo data was not changed",
	}
	for _, check := range checks {
		if !strings.Contains(output, check) {
			t.Errorf("printRemoval() output does not contain %q:\n%s", check, output)
		}
	}

	affectedIndex := strings.Index(output, "  affected_area: 9")
	sosIndex := strings.Index(output, "  sos_request: 30")
	if affectedIndex == -1 || sosIndex == -1 {
		t.Fatal("printRemoval() did not report reset counts")
	}
	if affectedIndex > sosIndex {
		t.Errorf("printRemoval() counts are not sorted:\n%s", output)
	}
	if strings.Contains(output, "zero") {
		t.Errorf("printRemoval() reported a zero reset count:\n%s", output)
	}
}
