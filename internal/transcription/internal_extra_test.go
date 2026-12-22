//nolint:lll // Test fixtures and table assertions keep explicit one-line cases.
package transcription

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/httpclient"
)

//nolint:gocyclo // Coverage test keeps branch assertions explicit.
func TestAssemblyAIUploadAndSubmitErrorBranches(t *testing.T) {
	client := &AssemblyAIClient{}
	if _, err := client.uploadAudio(context.Background(), "key", filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("uploadAudio(missing) error = nil, want stat error")
	}
	large := filepath.Join(t.TempDir(), "large.bin")
	if err := os.WriteFile(large, []byte(strings.Repeat("x", 16)), 0o600); err != nil {
		t.Fatalf("write large fixture: %v", err)
	}
	client = &AssemblyAIClient{MaxAudioBytes: 8}
	if _, err := client.uploadAudio(context.Background(), "key", large); err == nil {
		t.Fatal("uploadAudio(oversized) error = nil, want size error")
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/upload":
			_, _ = io.WriteString(w, `{}`)
		case "/v2/transcript":
			_, _ = io.WriteString(w, `{}`)
		case "/v2/transcript/abc":
			_, _ = io.WriteString(w, `{"status":"unexpected"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	small := filepath.Join(t.TempDir(), "small.bin")
	if err := os.WriteFile(small, []byte("abc"), 0o600); err != nil {
		t.Fatalf("write small fixture: %v", err)
	}
	client = &AssemblyAIClient{
		BaseURL: server.URL,
		HTTP:    httpclient.New(httpclient.Options{Attempts: 1, HTTPClient: server.Client()}),
	}
	if _, err := client.uploadAudio(context.Background(), "key", small); err == nil || !strings.Contains(err.Error(), "missing upload_url") {
		t.Fatalf("uploadAudio(empty response) error = %v, want missing upload_url", err)
	}
	if _, err := client.submitTranscript(context.Background(), "key", assemblyAISubmitRequest{}); err == nil || !strings.Contains(err.Error(), "missing transcript id") {
		t.Fatalf("submitTranscript(empty response) error = %v, want missing id", err)
	}
	if _, err := client.fetchTranscript(context.Background(), "key", "abc"); err != nil {
		t.Fatalf("fetchTranscript(valid) error = %v, want nil", err)
	}

	bad := &AssemblyAIClient{BaseURL: "http://[::1"}
	if _, err := bad.uploadAudio(context.Background(), "key", small); err == nil {
		t.Fatal("uploadAudio(bad base URL) error = nil, want request error")
	}
	if _, err := bad.fetchTranscript(context.Background(), "key", "abc"); err == nil {
		t.Fatal("fetchTranscript(bad base URL) error = nil, want request error")
	}

	if _, err := newAssemblyAIRequest(context.Background(), http.MethodGet, "http://[::1", "key", http.NoBody); err == nil {
		t.Fatal("newAssemblyAIRequest(invalid URL) error = nil, want error")
	}
	if err := client.decodeResponse(&http.Response{Body: errorReadCloser{}}, &assemblyAITranscript{}); err == nil {
		t.Fatal("decodeResponse(read error) error = nil, want error")
	}
	errorResp := &http.Response{StatusCode: http.StatusBadGateway, Body: io.NopCloser(strings.NewReader(""))}
	if err := assemblyAIResponseError(errorResp, "key"); !strings.Contains(err.Error(), "Bad Gateway") {
		t.Fatalf("assemblyAIResponseError(empty) = %v, want status text", err)
	}
	if !assemblyAISuccessStatus(http.StatusOK) || assemblyAISuccessStatus(http.StatusMultipleChoices) {
		t.Fatal("assemblyAISuccessStatus() boundary mismatch")
	}
	if err := assemblyAITranscriptError(assemblyAITranscript{}, "key"); err == nil || !strings.Contains(err.Error(), "without detail") {
		t.Fatalf("assemblyAITranscriptError(empty) = %v, want default detail", err)
	}
}

type errorReadCloser struct{}

func (errorReadCloser) Read([]byte) (int, error) { return 0, errors.New("read failed") }
func (errorReadCloser) Close() error             { return nil }

type transcriptionCoverageTransport func(*http.Request) (*http.Response, error)

func (fn transcriptionCoverageTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

func TestAssemblyAIRequestErrorsAndMultipartClosedWriter(t *testing.T) {
	bad := &AssemblyAIClient{BaseURL: "http://[::1"}
	if _, err := bad.submitTranscript(context.Background(), "key", assemblyAISubmitRequest{}); err == nil {
		t.Fatal("submitTranscript(bad base URL) error = nil, want error")
	}
	fetchFail := &AssemblyAIClient{
		BaseURL: "http://example.test",
		HTTP: httpclient.New(httpclient.Options{
			Attempts: 1,
			HTTPClient: &http.Client{Transport: transcriptionCoverageTransport(func(*http.Request) (*http.Response, error) {
				return nil, errors.New("transport failed")
			})},
		}),
	}
	if _, err := fetchFail.fetchTranscript(context.Background(), "key", "id"); err == nil {
		t.Fatal("fetchTranscript(transport error) error = nil, want error")
	}
	if runtime.GOOS != "windows" {
		path := filepath.Join(t.TempDir(), "unreadable.bin")
		if err := os.WriteFile(path, []byte("x"), 0o000); err != nil {
			t.Fatalf("write unreadable fixture: %v", err)
		}
		if _, err := (&AssemblyAIClient{}).uploadAudio(context.Background(), "key", path); err == nil {
			t.Fatal("uploadAudio(unreadable file) error = nil, want open error")
		}
	}
}

func TestPollTranscriptFetchAndWaitErrors(t *testing.T) {
	client := &AssemblyAIClient{BaseURL: "http://[::1"}
	if _, err := client.pollTranscript(context.Background(), "key", "id"); err == nil {
		t.Fatal("pollTranscript(bad URL) error = nil, want error")
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"status":"queued"}`)
	}))
	defer server.Close()
	client = &AssemblyAIClient{
		BaseURL: server.URL,
		HTTP:    httpclient.New(httpclient.Options{Attempts: 1, HTTPClient: server.Client()}),
		Clock:   func() time.Time { return time.Now().Add(2 * time.Hour) },
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	if _, err := client.pollTranscript(ctx, "key", "id"); err == nil {
		t.Fatal("pollTranscript(expired deadline) error = nil, want error")
	}
}

func TestMultipartAndPollBranches(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	if _, _, err := multipartTranscriptionBody(normalizedRequest{Model: "m", ResponseFormat: "json"}, missing); err == nil {
		t.Fatal("multipartTranscriptionBody(missing file) error = nil, want error")
	}
	if err := writeMultipartFile(nil, missing); err == nil {
		t.Fatal("writeMultipartFile(nil writer) error = nil, want error")
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"status":"unexpected"}`)
	}))
	defer server.Close()
	client := &AssemblyAIClient{
		BaseURL: server.URL,
		HTTP:    httpclient.New(httpclient.Options{Attempts: 1, HTTPClient: server.Client()}),
	}
	if _, err := client.pollTranscript(context.Background(), "key", "id"); err == nil || !strings.Contains(err.Error(), "unexpected transcript status") {
		t.Fatalf("pollTranscript(unexpected status) = %v, want status error", err)
	}
}
