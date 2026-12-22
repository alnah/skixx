package transcription_test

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

	"github.com/alnah/skixx/internal/config"
	"github.com/alnah/skixx/internal/httpclient"
	"github.com/alnah/skixx/internal/transcription"
)

type publicErrReader struct{}

func (publicErrReader) Read([]byte) (int, error) { return 0, errors.New("read failed") }

type publicRoundTripFunc func(*http.Request) (*http.Response, error)

func (fn publicRoundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

func newPublicAssemblyAIClient(baseURL string) *transcription.AssemblyAIClient {
	return &transcription.AssemblyAIClient{
		APIKey:  "key",
		BaseURL: baseURL,
		HTTP:    httpclient.New(httpclient.Options{Attempts: 1}),
	}
}

func writePublicAudio(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audio.bin")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write audio fixture: %v", err)
	}
	return path
}

func TestAssemblyAITranscribeFileErrors(t *testing.T) {
	audio := writePublicAudio(t, []byte("abc"))
	client := newPublicAssemblyAIClient("http://example.test")
	if _, err := client.Transcribe(context.Background(), transcription.Request{
		FilePath: filepath.Join(t.TempDir(), "missing"),
	}); err == nil {
		t.Fatal("Transcribe(missing file) error = nil, want error")
	}
	client.MaxAudioBytes = 2
	if _, err := client.Transcribe(context.Background(), transcription.Request{
		FilePath: audio,
	}); err == nil {
		t.Fatal("Transcribe(oversized audio) error = nil, want error")
	}
	client.MaxAudioBytes = 0

	if runtime.GOOS != "windows" {
		unreadable := writePublicAudio(t, []byte("abc"))
		if err := os.Chmod(unreadable, 0o000); err != nil {
			t.Fatalf("chmod unreadable audio: %v", err)
		}
		if _, err := client.Transcribe(context.Background(), transcription.Request{
			FilePath: unreadable,
		}); err == nil {
			t.Fatal("Transcribe(unreadable audio) error = nil, want error")
		}
	}

	badURL := newPublicAssemblyAIClient("http://[::1")
	if _, err := badURL.Transcribe(context.Background(), transcription.Request{
		FilePath: audio,
	}); err == nil {
		t.Fatal("Transcribe(bad base URL) error = nil, want error")
	}

	transportErr := &transcription.AssemblyAIClient{
		APIKey:  "key",
		BaseURL: "http://example.test",
		HTTP: httpclient.New(httpclient.Options{
			Attempts: 1,
			HTTPClient: &http.Client{Transport: publicRoundTripFunc(
				func(*http.Request) (*http.Response, error) {
					return nil, errors.New("transport failed")
				},
			)},
		}),
	}
	if _, err := transportErr.Transcribe(context.Background(), transcription.Request{
		FilePath: audio,
	}); err == nil {
		t.Fatal("Transcribe(transport error) error = nil, want error")
	}
}

func TestAssemblyAITranscribeUploadAndReadErrors(t *testing.T) {
	audio := writePublicAudio(t, []byte("abc"))
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("unexpected request")
	}))
	defer server.Close()
	emptyUpload := newPublicAssemblyAIClient(server.URL)
	emptyUpload.HTTP = httpclient.New(httpclient.Options{
		Attempts: 1,
		HTTPClient: &http.Client{Transport: publicRoundTripFunc(
			func(*http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(`{}`)),
				}, nil
			},
		)},
	})
	if _, err := emptyUpload.Transcribe(context.Background(), transcription.Request{
		FilePath: audio,
	}); err == nil || !strings.Contains(err.Error(), "missing upload_url") {
		t.Fatalf("Transcribe(empty upload) error = %v, want missing upload_url", err)
	}

	readClient := newPublicAssemblyAIClient("http://example.test")
	readClient.HTTP = httpclient.New(httpclient.Options{
		Attempts: 1,
		HTTPClient: &http.Client{Transport: publicRoundTripFunc(
			func(request *http.Request) (*http.Response, error) {
				body := `{"upload_url":"https://cdn.test/a"}`
				if request.URL.Path == "/v2/transcript" {
					body = `{"id":"abc","status":"queued"}`
				}
				var reader io.Reader = strings.NewReader(body)
				if request.Method == http.MethodGet {
					reader = publicErrReader{}
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(reader),
				}, nil
			},
		)},
	})
	if _, err := readClient.Transcribe(context.Background(), transcription.Request{
		FilePath: audio,
	}); err == nil || !strings.Contains(err.Error(), "read response") {
		t.Fatalf("Transcribe(poll read error) error = %v, want read response", err)
	}
}

func TestAssemblyAITranscribePollingErrors(t *testing.T) {
	audio := writePublicAudio(t, []byte("abc"))
	tests := []struct {
		name     string
		handler  http.HandlerFunc
		wantText string
		wantErr  string
		clock    func() time.Time
		timeout  time.Duration
	}{
		{
			name: "submit empty",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v2/upload" {
					_, _ = io.WriteString(w, `{"upload_url":"https://cdn.test/a"}`)
					return
				}
				_, _ = io.WriteString(w, `{}`)
			},
			wantErr: "missing transcript id",
		},
		{
			name: "poll unexpected status",
			handler: func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v2/upload":
					_, _ = io.WriteString(w, `{"upload_url":"https://cdn.test/a"}`)
				case "/v2/transcript":
					_, _ = io.WriteString(w, `{"id":"abc","status":"queued"}`)
				default:
					_, _ = io.WriteString(w, `{"status":"unexpected"}`)
				}
			},
			wantErr: "unexpected transcript status",
		},
		{
			name: "poll empty error detail",
			handler: func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v2/upload":
					_, _ = io.WriteString(w, `{"upload_url":"https://cdn.test/a"}`)
				case "/v2/transcript":
					_, _ = io.WriteString(w, `{"id":"abc","status":"queued"}`)
				default:
					_, _ = io.WriteString(w, `{"status":"error"}`)
				}
			},
			wantErr: "without detail",
		},
		{
			name: "upstream status empty body",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusBadGateway)
			},
			wantErr: "Bad Gateway",
		},
		{
			name: "poll deadline",
			handler: func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v2/upload":
					_, _ = io.WriteString(w, `{"upload_url":"https://cdn.test/a"}`)
				case "/v2/transcript":
					_, _ = io.WriteString(w, `{"id":"abc","status":"queued"}`)
				default:
					_, _ = io.WriteString(w, `{"status":"queued"}`)
				}
			},
			clock:   func() time.Time { return time.Now().Add(2 * time.Hour) },
			timeout: time.Hour,
			wantErr: "deadline",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runPollingErrorCase(t, audio, tt.handler, tt.clock, tt.timeout, tt.wantErr)
		})
	}
}

func runPollingErrorCase(
	t *testing.T,
	audio string,
	httpHandler http.HandlerFunc,
	clock func() time.Time,
	timeout time.Duration,
	wantErr string,
) {
	t.Helper()
	server := httptest.NewServer(httpHandler)
	defer server.Close()
	client := newPublicAssemblyAIClient(server.URL)
	client.Clock = clock
	ctx := context.Background()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	_, err := client.Transcribe(ctx, transcription.Request{FilePath: audio})
	if err == nil || !strings.Contains(err.Error(), wantErr) {
		t.Fatalf("Transcribe() error = %v, want containing %q", err, wantErr)
	}
}

func TestOpenAITranscribeMultipartCopyError(t *testing.T) {
	client := transcription.NewClient(transcription.Config{
		Credentials: config.Credentials{OpenAIAPIKey: "key"},
		BaseURL:     "http://example.test",
	})
	if _, err := client.Transcribe(context.Background(), transcription.Request{
		FilePath: t.TempDir(),
	}); err == nil {
		t.Fatal("Transcribe(directory path) error = nil, want multipart copy error")
	}
}
