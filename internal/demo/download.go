package demo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const defaultMaxDownloadBytes int64 = 100 * 1024 * 1024

type Fetcher struct {
	Client   *http.Client
	MaxBytes int64
	Out      io.Writer
}

// Fetch returns a verified local path to the source archive. A cached copy is
// reused without touching the network. Downloads are written to a .part file
// and renamed only after the checksum matches, so an interrupted download can
// never masquerade as a valid cache entry.
func (f *Fetcher) Fetch(ctx context.Context, datasetKey, sourceURL, expectedSHA, cacheDir string) (string, bool, error) {
	if !validSHA256(expectedSHA) {
		return "", false, fmt.Errorf("expected SHA-256 is invalid")
	}
	if !validDatasetKey(datasetKey) {
		return "", false, fmt.Errorf("invalid dataset key %q", datasetKey)
	}

	out := f.Out
	if out == nil {
		out = io.Discard
	}
	maxBytes := f.MaxBytes
	if maxBytes <= 0 {
		maxBytes = defaultMaxDownloadBytes
	}

	dir := filepath.Join(cacheDir, datasetKey, expectedSHA)
	cachePath := filepath.Join(dir, "source.zip")
	if info, err := os.Stat(cachePath); err == nil && !info.IsDir() {
		if err := verifyFile(cachePath, expectedSHA); err == nil {
			return cachePath, true, nil
		}
		fmt.Fprintf(out, "cached dataset checksum mismatch; downloading a fresh copy\n")
		if err := os.Remove(cachePath); err != nil {
			return "", false, fmt.Errorf("remove corrupt cache entry %s: %w", cachePath, err)
		}
	}

	if strings.TrimSpace(sourceURL) == "" {
		return "", false, fmt.Errorf("dataset is not cached and no source URL is configured")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", false, fmt.Errorf("create cache directory: %w", err)
	}

	fmt.Fprintf(out, "downloading dataset from %s\n", sourceURL)
	client := f.Client
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Minute}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, sourceURL, nil)
	if err != nil {
		return "", false, fmt.Errorf("create download request: %w", err)
	}

	response, err := client.Do(request)
	if err != nil {
		return "", false, fmt.Errorf("download %s: %w (check network or proxy access; a verified cache in %s can be reused offline)", sourceURL, err, dir)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return "", false, fmt.Errorf("download %s: unexpected HTTP status %s", sourceURL, response.Status)
	}
	if response.ContentLength > maxBytes {
		return "", false, fmt.Errorf("download %s is %d bytes, above the %d byte limit", sourceURL, response.ContentLength, maxBytes)
	}

	partPath := cachePath + ".part"
	file, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return "", false, fmt.Errorf("create cache file: %w", err)
	}
	defer func() {
		_ = file.Close()
		_ = os.Remove(partPath)
	}()

	hash := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(file, hash), io.LimitReader(response.Body, maxBytes+1))
	closeErr := file.Close()
	if copyErr != nil {
		return "", false, fmt.Errorf("download %s: %w", sourceURL, copyErr)
	}
	if closeErr != nil {
		return "", false, fmt.Errorf("write cache file: %w", closeErr)
	}
	if written > maxBytes {
		return "", false, fmt.Errorf("download %s exceeds the %d byte limit", sourceURL, maxBytes)
	}

	actualSHA := hex.EncodeToString(hash.Sum(nil))
	if actualSHA != expectedSHA {
		return "", false, fmt.Errorf("checksum mismatch for %s: expected %s, got %s", sourceURL, expectedSHA, actualSHA)
	}
	if err := os.Rename(partPath, cachePath); err != nil {
		return "", false, fmt.Errorf("store verified download: %w", err)
	}

	return cachePath, false, nil
}

func verifyFile(path, expectedSHA string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()

	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return err
	}
	actualSHA := hex.EncodeToString(hash.Sum(nil))
	if actualSHA != expectedSHA {
		return fmt.Errorf("expected %s, got %s", expectedSHA, actualSHA)
	}
	return nil
}
