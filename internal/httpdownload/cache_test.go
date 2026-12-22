package httpdownload

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileCacheStoreLoadRoundTrip(t *testing.T) {
	cache, err := NewFileCache(t.TempDir())
	if err != nil {
		t.Fatalf("NewFileCache() error = %v, want nil", err)
	}
	request := Request{URL: "https://example.test/page", MaxBytes: 0}
	response := Response{
		URL:         request.URL,
		ContentType: "text/html",
		Bytes:       []byte("cached body"),
	}

	if storeErr := cache.Store(request, response); storeErr != nil {
		t.Fatalf("Store() error = %v, want nil", storeErr)
	}
	got, ok, err := cache.Load(request)
	if err != nil {
		t.Fatalf("Load() error = %v, want nil", err)
	}
	if !ok {
		t.Fatal("Load() hit = false, want true")
	}
	if got.URL != response.URL || got.ContentType != response.ContentType || string(got.Bytes) != string(response.Bytes) {
		t.Fatalf("Load() response = %#v, want %#v", got, response)
	}
}

func TestFileCacheLoadMissInvalidAndOversized(t *testing.T) {
	dir := t.TempDir()
	cache, err := NewFileCache(dir)
	if err != nil {
		t.Fatalf("NewFileCache() error = %v, want nil", err)
	}
	request := Request{URL: "https://example.test/page", MaxBytes: 3}
	if _, ok, loadErr := cache.Load(request); loadErr != nil || ok {
		t.Fatalf("Load(missing) = (_, %v, %v), want miss nil error", ok, loadErr)
	}

	if writeErr := os.WriteFile(cache.path(request.URL), []byte("not json"), 0o600); writeErr != nil {
		t.Fatalf("write invalid cache entry: %v", writeErr)
	}
	if _, _, loadErr := cache.Load(request); loadErr == nil {
		t.Fatal("Load(invalid json) error = nil, want decode error")
	}

	response := Response{URL: request.URL, ContentType: "text/plain", Bytes: []byte("four")}
	if storeErr := cache.Store(request, response); storeErr != nil {
		t.Fatalf("Store(oversized) error = %v, want nil", err)
	}
	if _, ok, loadErr := cache.Load(request); loadErr != nil || ok {
		t.Fatalf("Load(oversized) = (_, %v, %v), want miss nil error", ok, loadErr)
	}
}

func TestFileCacheRejectsEmptyAndUnwritableDirectories(t *testing.T) {
	if _, err := NewFileCache(""); err == nil {
		t.Fatal("NewFileCache(empty) error = nil, want error")
	}

	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatalf("write directory blocker: %v", err)
	}
	if _, err := NewFileCache(file); err == nil {
		t.Fatal("NewFileCache(file path) error = nil, want error")
	}

	dir := t.TempDir()
	cache, err := NewFileCache(dir)
	if err != nil {
		t.Fatalf("NewFileCache() error = %v, want nil", err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatalf("remove cache directory: %v", err)
	}
	if err := cache.Store(Request{URL: "https://example.test/page"}, Response{}); err == nil {
		t.Fatal("Store(missing cache directory) error = nil, want error")
	}
}
