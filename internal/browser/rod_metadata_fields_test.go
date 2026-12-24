package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/egress"
)

// TestResponseMetadataReportsKnownContentLengthBytes pins body_bytes to the
// declared Content-Length so callers can budget without reading the body.
func TestResponseMetadataReportsKnownContentLengthBytes(t *testing.T) {
	const bodySize = 1536
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Length", strconv.Itoa(bodySize))
		_, _ = w.Write(make([]byte, bodySize))
	}))
	defer server.Close()

	fields := captureMetadataFields(t, server.URL+"/body")

	if got := requireMetadataInteger(t, fields, "body_bytes"); got != bodySize {
		t.Fatalf("metadata body_bytes = %d, want %d; fields: %v", got, bodySize, fields)
	}
	requireNotTruncated(t, fields)
	if _, ok := fields["redirects"]; ok {
		t.Fatalf("metadata redirects = %v, want omitted without redirects", fields["redirects"])
	}
	requireElapsedMS(t, fields)
}

// TestResponseMetadataPrefersContentLengthOverReadBound keeps body_bytes equal
// to the declared size even when the body exceeds the internal read bound.
func TestResponseMetadataPrefersContentLengthOverReadBound(t *testing.T) {
	const bodySize = 2 << 20
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.Itoa(bodySize))
		chunk := make([]byte, 64<<10)
		for written := 0; written < bodySize; written += len(chunk) {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	}))
	defer server.Close()

	fields := captureMetadataFields(t, server.URL+"/large")

	if got := requireMetadataInteger(t, fields, "body_bytes"); got != bodySize {
		t.Fatalf("metadata body_bytes = %d, want declared Content-Length %d; fields: %v", got, bodySize, fields)
	}
	requireNotTruncated(t, fields)
	requireElapsedMS(t, fields)
}

// TestResponseMetadataCountsReadBytesWithoutContentLength covers chunked
// responses: body_bytes must report the bytes actually read.
func TestResponseMetadataCountsReadBytesWithoutContentLength(t *testing.T) {
	const bodySize = 3000
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_ = http.NewResponseController(w).Flush()
		_, _ = w.Write(make([]byte, bodySize))
	}))
	defer server.Close()

	fields := captureMetadataFields(t, server.URL+"/chunked")

	if got := requireMetadataInteger(t, fields, "body_bytes"); got != bodySize {
		t.Fatalf("metadata body_bytes = %d, want read bytes %d; fields: %v", got, bodySize, fields)
	}
	requireNotTruncated(t, fields)
	requireElapsedMS(t, fields)
}

// TestResponseMetadataMarksBodyTruncatedAtReadBound requires a bounded read:
// an unbounded body must stop at the bound and flag truncation.
func TestResponseMetadataMarksBodyTruncatedAtReadBound(t *testing.T) {
	const sentBytes = 4 << 20
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(http.StatusOK)
		_ = http.NewResponseController(w).Flush()
		chunk := make([]byte, 64<<10)
		for written := 0; written < sentBytes; written += len(chunk) {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	}))
	defer server.Close()

	fields := captureMetadataFields(t, server.URL+"/unbounded")

	if truncated := requireMetadataBool(t, fields, "body_truncated"); !truncated {
		t.Fatalf("metadata body_truncated = false, want true; fields: %v", fields)
	}
	readBytes := requireMetadataInteger(t, fields, "body_bytes")
	if readBytes <= 0 || readBytes >= sentBytes {
		t.Fatalf("metadata body_bytes = %d, want a bounded value in (0, %d); fields: %v", readBytes, sentBytes, fields)
	}
	requireElapsedMS(t, fields)
}

// TestResponseMetadataReportsRedirectChain requires the ordered redirect URLs,
// final URL included, excluding the initial URL.
func TestResponseMetadataReportsRedirectChain(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/start":
			http.Redirect(w, r, server.URL+"/middle", http.StatusFound)
		case "/middle":
			http.Redirect(w, r, server.URL+"/final", http.StatusMovedPermanently)
		case "/final":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Content-Length", "5")
			_, _ = io.WriteString(w, "final")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	fields := captureMetadataFields(t, server.URL+"/start")

	if got := metadataStringField(t, fields, "url"); got != server.URL+"/final" {
		t.Fatalf("metadata url = %q, want final URL %q; fields: %v", got, server.URL+"/final", fields)
	}
	wantRedirects := []string{server.URL + "/middle", server.URL + "/final"}
	gotRedirects := requireMetadataStrings(t, fields, "redirects")
	if len(gotRedirects) != len(wantRedirects) {
		t.Fatalf("metadata redirects = %v, want %v", gotRedirects, wantRedirects)
	}
	for index := range wantRedirects {
		if gotRedirects[index] != wantRedirects[index] {
			t.Fatalf("metadata redirects = %v, want %v", gotRedirects, wantRedirects)
		}
	}
	if got := requireMetadataInteger(t, fields, "body_bytes"); got != 5 {
		t.Fatalf("metadata body_bytes = %d, want 5; fields: %v", got, fields)
	}
	requireElapsedMS(t, fields)
}

// TestResponseMetadataMeasuresElapsedUntilBodyRead requires elapsed_ms to
// include body transfer, not just response headers.
func TestResponseMetadataMeasuresElapsedUntilBodyRead(t *testing.T) {
	const bodyDelay = 80 * time.Millisecond
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Length", "8")
		_, _ = io.WriteString(w, "head")
		_ = http.NewResponseController(w).Flush()
		time.Sleep(bodyDelay)
		_, _ = io.WriteString(w, "tail")
	}))
	defer server.Close()

	fields := captureMetadataFields(t, server.URL+"/slow-body")

	elapsed := requireElapsedMS(t, fields)
	const minElapsedMS = 50
	if elapsed < minElapsedMS {
		t.Fatalf("metadata elapsed_ms = %d, want >= %d covering the delayed body; fields: %v", elapsed, minElapsedMS, fields)
	}
	if got := requireMetadataInteger(t, fields, "body_bytes"); got != 8 {
		t.Fatalf("metadata body_bytes = %d, want 8; fields: %v", got, fields)
	}
}

// captureMetadataFields probes rawURL and returns the JSON view of the
// metadata so assertions track the documented JSON contract, not Go fields.
func captureMetadataFields(t *testing.T, rawURL string) map[string]any {
	t.Helper()
	metadata, err := probeResponseMetadata(context.Background(), rawURL, egress.TestPolicy())
	if err != nil {
		t.Fatalf("ResponseMetadata(%q) error = %v, want nil", rawURL, err)
	}
	encoded, err := json.Marshal(metadata)
	if err != nil {
		t.Fatalf("marshal response metadata: %v", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	var fields map[string]any
	if err := decoder.Decode(&fields); err != nil {
		t.Fatalf("decode response metadata %s: %v", encoded, err)
	}
	return fields
}

func requireMetadataInteger(t *testing.T, fields map[string]any, name string) int64 {
	t.Helper()
	value, ok := fields[name]
	if !ok {
		t.Fatalf("metadata JSON missing %q; fields: %v", name, fields)
	}
	number, ok := value.(json.Number)
	if !ok {
		t.Fatalf("metadata %q = %#v, want integer", name, value)
	}
	parsed, err := number.Int64()
	if err != nil {
		t.Fatalf("metadata %q = %v, want integer", name, number)
	}
	return parsed
}

func requireMetadataBool(t *testing.T, fields map[string]any, name string) bool {
	t.Helper()
	value, ok := fields[name]
	if !ok {
		t.Fatalf("metadata JSON missing %q; fields: %v", name, fields)
	}
	parsed, ok := value.(bool)
	if !ok {
		t.Fatalf("metadata %q = %#v, want bool", name, value)
	}
	return parsed
}

func requireMetadataStrings(t *testing.T, fields map[string]any, name string) []string {
	t.Helper()
	value, ok := fields[name]
	if !ok {
		t.Fatalf("metadata JSON missing %q; fields: %v", name, fields)
	}
	items, ok := value.([]any)
	if !ok {
		t.Fatalf("metadata %q = %#v, want array", name, value)
	}
	parsed := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			t.Fatalf("metadata %q contains %#v, want string", name, item)
		}
		parsed = append(parsed, text)
	}
	return parsed
}

func metadataStringField(t *testing.T, fields map[string]any, name string) string {
	t.Helper()
	value, ok := fields[name]
	if !ok {
		t.Fatalf("metadata JSON missing %q; fields: %v", name, fields)
	}
	parsed, ok := value.(string)
	if !ok {
		t.Fatalf("metadata %q = %#v, want string", name, value)
	}
	return parsed
}

func requireElapsedMS(t *testing.T, fields map[string]any) int64 {
	t.Helper()
	elapsed := requireMetadataInteger(t, fields, "elapsed_ms")
	if elapsed < 0 {
		t.Fatalf("metadata elapsed_ms = %d, want >= 0", elapsed)
	}
	return elapsed
}

func requireNotTruncated(t *testing.T, fields map[string]any) {
	t.Helper()
	value, ok := fields["body_truncated"]
	if !ok {
		return
	}
	truncated, ok := value.(bool)
	if !ok {
		t.Fatalf("metadata body_truncated = %#v, want bool", value)
	}
	if truncated {
		t.Fatalf("metadata body_truncated = true, want false; fields: %v", fields)
	}
}
