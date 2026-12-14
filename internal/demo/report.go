package demo

import (
	"fmt"
	"io"
	"sort"
	"time"
)

type Counts struct {
	Areas          int
	Reports        int
	SOS            int
	Relief         int
	Categories     int
	CommandCenters int
}

type Summary struct {
	DatasetKey     string
	DatasetVersion string
	DisasterName   string
	DisasterRefID  string
	StartsAt       time.Time
	EndsAt         time.Time
	SourceURL      string
	SourceSHA      string
	SeedSHA        string
	Counts         Counts
	ResetCounts    ResetCounts
}

func (s *Summary) Print(out io.Writer) {
	fmt.Fprintln(out, "demo setup complete")
	if len(s.ResetCounts) > 0 {
		fmt.Fprintln(out, "removed previously tracked demo rows:")
		printResetCounts(out, s.ResetCounts)
	}
	fmt.Fprintf(out, "  dataset: %s (%s)\n", s.DatasetKey, s.DatasetVersion)
	fmt.Fprintf(out, "  disaster: %s\n", s.DisasterName)
	fmt.Fprintf(out, "  disaster ref_id: %s\n", s.DisasterRefID)
	fmt.Fprintf(out, "  window: %s to %s\n", s.StartsAt.UTC().Format(time.RFC3339), s.EndsAt.UTC().Format(time.RFC3339))
	fmt.Fprintf(out, "  affected areas: %d\n", s.Counts.Areas)
	fmt.Fprintf(out, "  affected-area reports: %d\n", s.Counts.Reports)
	fmt.Fprintf(out, "  SOS requests: %d\n", s.Counts.SOS)
	fmt.Fprintf(out, "  relief requests: %d\n", s.Counts.Relief)
	fmt.Fprintf(out, "  relief categories: %d\n", s.Counts.Categories)
	fmt.Fprintf(out, "  command centers: %d\n", s.Counts.CommandCenters)
	fmt.Fprintf(out, "  source: %s\n", s.SourceURL)
	fmt.Fprintf(out, "  source sha256: %s\n", s.SourceSHA)
	fmt.Fprintf(out, "  seed sha256: %s\n", s.SeedSHA)
	fmt.Fprintln(out)
	fmt.Fprintln(out, "Set VITE_DISASTER_REF_ID to the disaster ref_id above to open the demo in the web app.")
	fmt.Fprintf(out, "Try: GET /api/v1/disasters/%s/command-center\n", s.DisasterRefID)
}

func printRemoval(out io.Writer, datasetKey string, counts ResetCounts) {
	fmt.Fprintf(out, "removed demo data for %s\n", datasetKey)
	printResetCounts(out, counts)
	fmt.Fprintln(out, "non-demo data was not changed")
}

func printResetCounts(out io.Writer, counts ResetCounts) {
	keys := make([]string, 0, len(counts))
	total := int64(0)
	for key, count := range counts {
		if count > 0 {
			keys = append(keys, key)
			total += count
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		fmt.Fprintf(out, "  %s: %d\n", key, counts[key])
	}
	if total == 0 {
		fmt.Fprintln(out, "  no demo rows were tracked")
	}
}
