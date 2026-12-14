package demo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestFetchDownloadsAndReusesCache(t *testing.T) {
	payload := []byte("sentinel-1 flood polygons")
	expectedSHA := sha256Hex(payload)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	fetcher := &Fetcher{Client: server.Client(), MaxBytes: 1024, Out: io.Discard}
	cacheDir := t.TempDir()

	path, cached, err := fetcher.Fetch(context.Background(), "test", server.URL, expectedSHA, cacheDir)
	if err != nil {
		t.Fatalf("Fetch() error = %v", err)
	}
	if cached {
		t.Error("cached = true on first fetch")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if string(data) != string(payload) {
		t.Errorf("downloaded data = %q, want %q", data, payload)
	}
	if got := requests.Load(); got != 1 {
		t.Errorf("requests = %d, want 1", got)
	}

	secondPath, cached, err := fetcher.Fetch(context.Background(), "test", server.URL, expectedSHA, cacheDir)
	if err != nil {
		t.Fatalf("second Fetch() error = %v", err)
	}
	if !cached {
		t.Error("cached = false on second fetch")
	}
	if secondPath != path {
		t.Errorf("second path = %q, want %q", secondPath, path)
	}
	if got := requests.Load(); got != 1 {
		t.Errorf("requests = %d, want 1 after cache hit", got)
	}
}

func TestFetchRejectsChecksumMismatch(t *testing.T) {
	payload := []byte("tampered data")
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	expectedSHA := sha256Hex([]byte("different data"))
	fetcher := &Fetcher{Client: server.Client(), MaxBytes: 1024, Out: io.Discard}
	cacheDir := t.TempDir()

	_, _, err := fetcher.Fetch(context.Background(), "test", server.URL, expectedSHA, cacheDir)
	if err == nil {
		t.Fatal("Fetch() error = nil, want a checksum error")
	}
	if !strings.Contains(err.Error(), "checksum mismatch") {
		t.Errorf("Fetch() error = %q, want checksum mismatch", err)
	}
	if got := requests.Load(); got != 1 {
		t.Errorf("requests = %d, want 1", got)
	}

	cachePath := filepath.Join(cacheDir, "test", expectedSHA, "source.zip")
	if _, err := os.Stat(cachePath); !os.IsNotExist(err) {
		t.Errorf("unverified download was cached at %s", cachePath)
	}
}

func TestFetchReplacesCorruptCacheEntry(t *testing.T) {
	payload := []byte("correct data")
	expectedSHA := sha256Hex(payload)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	cacheDir := t.TempDir()
	cachePath := filepath.Join(cacheDir, "test", expectedSHA, "source.zip")
	if err := os.MkdirAll(filepath.Dir(cachePath), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(cachePath, []byte("corrupt"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	fetcher := &Fetcher{Client: server.Client(), MaxBytes: 1024, Out: io.Discard}
	path, cached, err := fetcher.Fetch(context.Background(), "test", server.URL, expectedSHA, cacheDir)
	if err != nil {
		t.Fatalf("Fetch() error = %v", err)
	}
	if cached {
		t.Error("cached = true after replacing a corrupt cache entry")
	}
	if path != cachePath {
		t.Errorf("path = %q, want %q", path, cachePath)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if string(data) != string(payload) {
		t.Errorf("data = %q, want %q", data, payload)
	}
	if got := requests.Load(); got != 1 {
		t.Errorf("requests = %d, want 1", got)
	}
}

func TestFetchRejectsHTTPErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer server.Close()

	fetcher := &Fetcher{Client: server.Client(), MaxBytes: 1024, Out: io.Discard}
	_, _, err := fetcher.Fetch(context.Background(), "test", server.URL, strings.Repeat("a", 64), t.TempDir())
	if err == nil {
		t.Fatal("Fetch() error = nil, want an HTTP error")
	}
	if !strings.Contains(err.Error(), "404") {
		t.Errorf("Fetch() error = %q, want the HTTP status", err)
	}
}

func TestFetchEnforcesContentLengthLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write(make([]byte, 100))
	}))
	defer server.Close()

	fetcher := &Fetcher{Client: server.Client(), MaxBytes: 10, Out: io.Discard}
	_, _, err := fetcher.Fetch(context.Background(), "test", server.URL, strings.Repeat("a", 64), t.TempDir())
	if err == nil {
		t.Fatal("Fetch() error = nil, want a size error")
	}
	if !strings.Contains(err.Error(), "limit") {
		t.Errorf("Fetch() error = %q, want a size limit error", err)
	}
}

func TestFetchEnforcesStreamingLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher, _ := w.(http.Flusher)
		_, _ = w.Write(make([]byte, 100))
		if flusher != nil {
			flusher.Flush()
		}
	}))
	defer server.Close()

	fetcher := &Fetcher{Client: server.Client(), MaxBytes: 10, Out: io.Discard}
	_, _, err := fetcher.Fetch(context.Background(), "test", server.URL, strings.Repeat("a", 64), t.TempDir())
	if err == nil {
		t.Fatal("Fetch() error = nil, want a size error")
	}
	if !strings.Contains(err.Error(), "exceeds") {
		t.Errorf("Fetch() error = %q, want an exceeds limit error", err)
	}
}

func TestFetchRequiresSourceURLWhenNotCached(t *testing.T) {
	fetcher := &Fetcher{Out: io.Discard}
	_, _, err := fetcher.Fetch(context.Background(), "test", "", strings.Repeat("a", 64), t.TempDir())
	if err == nil {
		t.Fatal("Fetch() error = nil, want an error")
	}
	if !strings.Contains(err.Error(), "no source URL") {
		t.Errorf("Fetch() error = %q, want no source URL", err)
	}
}

func TestFetchRejectsInvalidChecksum(t *testing.T) {
	fetcher := &Fetcher{Out: io.Discard}
	_, _, err := fetcher.Fetch(context.Background(), "test", "https://example.com/data.zip", "short", t.TempDir())
	if err == nil {
		t.Fatal("Fetch() error = nil, want an error")
	}
	if !strings.Contains(err.Error(), "SHA-256") {
		t.Errorf("Fetch() error = %q, want a SHA-256 error", err)
	}
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
