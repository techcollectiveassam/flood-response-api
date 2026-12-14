package demo

import (
	"context"
	"io"
	"strings"
	"testing"
)

func TestDefaultOptionsFromEnvironment(t *testing.T) {
	t.Setenv("DEMO_DATASET", "assam-2022")
	t.Setenv("DEMO_DATA_URL", "https://example.com/flood.zip")
	t.Setenv("DEMO_DATA_SHA256", strings.Repeat("A", 64))
	t.Setenv("DEMO_CACHE_DIR", "/tmp/demo-cache")
	t.Setenv("APP_ENV", "staging")

	options := DefaultOptions()
	if options.Dataset != "assam-2022" {
		t.Errorf("Dataset = %q", options.Dataset)
	}
	if options.DataURL != "https://example.com/flood.zip" {
		t.Errorf("DataURL = %q", options.DataURL)
	}
	if options.SHA256 != strings.Repeat("a", 64) {
		t.Errorf("SHA256 = %q, want lowercase", options.SHA256)
	}
	if options.CacheDir != "/tmp/demo-cache" {
		t.Errorf("CacheDir = %q", options.CacheDir)
	}
	if options.Environment != "staging" {
		t.Errorf("Environment = %q", options.Environment)
	}
}

func TestOptionsValidate(t *testing.T) {
	valid := func() Options {
		return Options{
			Dataset:  DefaultDataset,
			CacheDir: t.TempDir(),
			Out:      io.Discard,
		}
	}

	tests := []struct {
		name   string
		mutate func(*Options)
		want   string
	}{
		{"valid", func(o *Options) {}, ""},
		{"invalid dataset", func(o *Options) { o.Dataset = "../assam" }, "dataset"},
		{"empty cache", func(o *Options) { o.CacheDir = " " }, "cache"},
		{"remove only", func(o *Options) { o.Remove = true }, ""},
		{"remove with reset", func(o *Options) { o.Remove = true; o.Reset = true }, "cannot be combined"},
		{"remove with dry run", func(o *Options) { o.Remove = true; o.DryRun = true }, "cannot be combined"},
		{"remote without checksum", func(o *Options) { o.DataURL = "https://example.com/flood.zip" }, "sha256"},
		{"non-http URL", func(o *Options) {
			o.DataURL = "ftp://example.com/flood.zip"
			o.SHA256 = strings.Repeat("a", 64)
		}, "http"},
		{"bad checksum", func(o *Options) { o.SHA256 = "abc" }, "sha256"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			options := valid()
			tc.mutate(&options)
			err := options.Validate()
			if tc.want == "" {
				if err != nil {
					t.Fatalf("Validate() error = %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("Validate() error = nil, want an error")
			}
			if !strings.Contains(strings.ToLower(err.Error()), tc.want) {
				t.Errorf("Validate() error = %q, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestOptionsValidateSetsDiscardWriter(t *testing.T) {
	options := Options{Dataset: DefaultDataset, CacheDir: t.TempDir()}
	if err := options.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if options.Out == nil {
		t.Error("Out = nil, want io.Discard")
	}
}

func TestRunRefusesProductionWithoutForce(t *testing.T) {
	options := Options{
		Dataset:     DefaultDataset,
		CacheDir:    t.TempDir(),
		Environment: "production",
		Out:         io.Discard,
	}

	err := Run(context.Background(), options)
	if err == nil {
		t.Fatal("Run() error = nil, want a production guard error")
	}
	if !strings.Contains(err.Error(), "--force") {
		t.Errorf("Run() error = %q, want a --force hint", err)
	}
}
