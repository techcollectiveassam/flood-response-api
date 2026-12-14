package demo

import "testing"

func TestDatasetStateMatches(t *testing.T) {
	state := DatasetState{
		Version:     "v1",
		SourceURL:   "https://example.com/source.zip",
		SourceSHA:   "source",
		SeedSHA:     "seed",
		RecordCount: 10,
	}

	if !state.Matches("source", "seed") {
		t.Error("Matches() = false for identical hashes")
	}
	if state.Matches("other", "seed") {
		t.Error("Matches() = true for a different source hash")
	}
	if state.Matches("source", "other") {
		t.Error("Matches() = true for a different seed hash")
	}
}
