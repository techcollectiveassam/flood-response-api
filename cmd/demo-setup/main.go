package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/joho/godotenv"
	"github.com/techcollectiveassam/flood-response-api/internal/demo"
)

func main() {
	_ = godotenv.Load()

	options := demo.DefaultOptions()
	flag.StringVar(&options.Dataset, "dataset", options.Dataset, "demo dataset key")
	flag.StringVar(&options.DataURL, "data-url", options.DataURL, "override source data URL (requires --sha256)")
	flag.StringVar(&options.SHA256, "sha256", options.SHA256, "override expected source SHA-256")
	flag.StringVar(&options.CacheDir, "cache-dir", options.CacheDir, "download cache directory")
	flag.BoolVar(&options.Remove, "remove", false, "delete tracked demo rows without reseeding")
	flag.BoolVar(&options.Reset, "reset", false, "delete tracked demo rows and reseed")
	flag.BoolVar(&options.DryRun, "dry-run", false, "download and validate without writing to the database")
	flag.BoolVar(&options.Force, "force", false, "allow seeding when APP_ENV=production")
	flag.Parse()

	if err := demo.Run(context.Background(), options); err != nil {
		fmt.Fprintf(os.Stderr, "demo setup: %v\n", err)
		os.Exit(1)
	}
}
