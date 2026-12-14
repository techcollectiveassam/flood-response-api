package demo

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
)

type Options struct {
	Dataset     string
	DataURL     string
	SHA256      string
	CacheDir    string
	Environment string
	Remove      bool
	Reset       bool
	DryRun      bool
	Force       bool
	Out         io.Writer
}

func DefaultOptions() Options {
	return Options{
		Dataset:     envOrDefault("DEMO_DATASET", DefaultDataset),
		DataURL:     strings.TrimSpace(os.Getenv("DEMO_DATA_URL")),
		SHA256:      strings.ToLower(strings.TrimSpace(os.Getenv("DEMO_DATA_SHA256"))),
		CacheDir:    envOrDefault("DEMO_CACHE_DIR", ".demo-cache"),
		Environment: envOrDefault("APP_ENV", "development"),
		Out:         os.Stdout,
	}
}

func (o *Options) Validate() error {
	o.DataURL = strings.TrimSpace(o.DataURL)
	o.SHA256 = strings.ToLower(strings.TrimSpace(o.SHA256))
	o.CacheDir = strings.TrimSpace(o.CacheDir)
	if !validDatasetKey(o.Dataset) {
		return fmt.Errorf("invalid dataset %q", o.Dataset)
	}
	if o.CacheDir == "" {
		return fmt.Errorf("cache directory is required")
	}
	if o.Remove && o.Reset {
		return fmt.Errorf("--remove and --reset cannot be combined")
	}
	if o.Remove && o.DryRun {
		return fmt.Errorf("--remove and --dry-run cannot be combined")
	}
	if o.DataURL != "" {
		parsed, err := url.ParseRequestURI(o.DataURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return fmt.Errorf("--data-url must be an http or https URL")
		}
		if o.SHA256 == "" {
			return fmt.Errorf("--data-url requires --sha256; refusing to download an unverified dataset")
		}
	}
	if o.SHA256 != "" && !validSHA256(o.SHA256) {
		return fmt.Errorf("--sha256 must be a 64 character lowercase hex SHA-256")
	}
	if o.Out == nil {
		o.Out = io.Discard
	}
	return nil
}

func envOrDefault(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
