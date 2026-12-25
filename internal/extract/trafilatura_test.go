package extract_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/extract"
)

func TestTrafilaturaExtractReturnsDecodedResult(t *testing.T) {
	pythonPath := buildFakePython(t)
	requestURL := "https://example.test/articles/trafilatura"

	result, err := extract.NewTrafilatura(defaultTrafilaturaOptions(pythonPath)).Extract(
		context.Background(),
		extract.Request{
			HTML: []byte("<html><body>source body</body></html>"),
			URL:  requestURL,
		},
	)
	if err != nil {
		t.Fatalf("Trafilatura.Extract(success) error = %v, want nil", err)
	}

	if result.Title != "Trafilatura title" {
		t.Fatalf("result title = %q, want Trafilatura title", result.Title)
	}
	if result.Text != "Trafilatura body text from "+requestURL {
		t.Fatalf("result text = %q, want Trafilatura body text with request URL", result.Text)
	}
	assertTrafilaturaMetadataString(t, result.Metadata, "author", "Test Author")
	assertTrafilaturaMetadataString(t, result.Metadata, "source", requestURL)
}

func TestTrafilaturaExtractReturnsErrEmptyForNull(t *testing.T) {
	pythonPath := buildFakePython(t)

	_, err := extract.NewTrafilatura(defaultTrafilaturaOptions(pythonPath)).Extract(
		context.Background(),
		extract.Request{
			HTML: []byte("<html><body>empty result</body></html>"),
			URL:  "https://example.test/articles/empty",
		},
	)
	if !errors.Is(err, extract.ErrEmpty) {
		t.Fatalf("Trafilatura.Extract(null) error = %v, want ErrEmpty", err)
	}
}

func TestTrafilaturaExtractReturnsErrInvalidOutput(t *testing.T) {
	pythonPath := buildFakePython(t)

	_, err := extract.NewTrafilatura(defaultTrafilaturaOptions(pythonPath)).Extract(
		context.Background(),
		extract.Request{
			HTML: []byte("<html><body>invalid output</body></html>"),
			URL:  "https://example.test/articles/invalid",
		},
	)
	if !errors.Is(err, extract.ErrInvalidOutput) {
		t.Fatalf("Trafilatura.Extract(invalid json) error = %v, want ErrInvalidOutput", err)
	}
}

func TestTrafilaturaExtractReturnsErrOutputTooLarge(t *testing.T) {
	pythonPath := buildFakePython(t)
	options := defaultTrafilaturaOptions(pythonPath)
	options.MaxOutputBytes = 128

	_, err := extract.NewTrafilatura(options).Extract(
		context.Background(),
		extract.Request{
			HTML: []byte("<html><body>oversized output</body></html>"),
			URL:  "https://example.test/articles/oversized",
		},
	)
	if !errors.Is(err, extract.ErrOutputTooLarge) {
		t.Fatalf("Trafilatura.Extract(oversized) error = %v, want ErrOutputTooLarge", err)
	}
}

func TestTrafilaturaExtractReportsNonZeroExitWithoutFullStderr(t *testing.T) {
	pythonPath := buildFakePython(t)
	options := defaultTrafilaturaOptions(pythonPath)
	options.MaxOutputBytes = 512

	_, err := extract.NewTrafilatura(options).Extract(
		context.Background(),
		extract.Request{
			HTML: []byte("<html><body>failed extraction</body></html>"),
			URL:  "https://example.test/articles/fail",
		},
	)
	if err == nil {
		t.Fatal("Trafilatura.Extract(non-zero exit) error = nil, want error")
	}
	if strings.Contains(err.Error(), "stderr-end") {
		t.Fatalf("Trafilatura.Extract(non-zero exit) error exposes full stderr")
	}
	if len(err.Error()) >= 4096 {
		t.Fatalf("Trafilatura.Extract(non-zero exit) error length = %d, want bounded stderr", len(err.Error()))
	}
}

func TestTrafilaturaExtractReturnsErrUnavailableForMissingBinary(t *testing.T) {
	pythonPath := filepath.Join(t.TempDir(), executableFileName("missing-python"))

	_, err := extract.NewTrafilatura(defaultTrafilaturaOptions(pythonPath)).Extract(
		context.Background(),
		extract.Request{
			HTML: []byte("<html><body>missing binary</body></html>"),
			URL:  "https://example.test/articles/missing",
		},
	)
	if !errors.Is(err, extract.ErrUnavailable) {
		t.Fatalf("Trafilatura.Extract(missing binary) error = %v, want ErrUnavailable", err)
	}
}

func TestTrafilaturaExtractReturnsDeadlineExceeded(t *testing.T) {
	pythonPath := buildFakePython(t)
	options := defaultTrafilaturaOptions(pythonPath)
	options.Timeout = 100 * time.Millisecond

	_, err := extract.NewTrafilatura(options).Extract(
		context.Background(),
		extract.Request{
			HTML: []byte("<html><body>timeout</body></html>"),
			URL:  "https://example.test/articles/timeout",
		},
	)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Trafilatura.Extract(timeout) error = %v, want context.DeadlineExceeded", err)
	}
}

func TestTrafilaturaExtractUsesMinimalEnvironment(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "test-provider-value")
	t.Setenv("SKIXX_TEST_SECRET", "test-secret-value")
	pythonPath := buildFakePython(t)

	result, err := extract.NewTrafilatura(defaultTrafilaturaOptions(pythonPath)).Extract(
		context.Background(),
		extract.Request{
			HTML: []byte("<html><body>environment</body></html>"),
			URL:  "https://example.test/articles/environment",
		},
	)
	if err != nil {
		t.Fatalf("Trafilatura.Extract(environment) error = %v, want nil", err)
	}

	var environment map[string]string
	if err := json.Unmarshal([]byte(result.Text), &environment); err != nil {
		t.Fatalf("decode child environment: %v", err)
	}

	allowed := map[string]struct{}{
		"PATH":             {},
		"HOME":             {},
		"TMPDIR":           {},
		"TEMP":             {},
		"TMP":              {},
		"SYSTEMROOT":       {},
		"WINDIR":           {},
		"PYTHONIOENCODING": {},
		"PYTHONWARNINGS":   {},
	}
	for name := range environment {
		if _, ok := allowed[strings.ToUpper(name)]; !ok {
			t.Errorf("child environment contains disallowed variable %q", name)
		}
	}
	for _, name := range []string{"OPENAI_API_KEY", "SKIXX_TEST_SECRET"} {
		if _, ok := environment[name]; ok {
			t.Errorf("child environment contains test variable %q", name)
		}
	}
	if value, ok := environmentValue(environment, "PATH"); !ok || value == "" {
		t.Error("child environment PATH is missing, want parent PATH")
	}
	if value, ok := environmentValue(environment, "PYTHONIOENCODING"); !ok || value != "utf-8" {
		t.Errorf("child environment PYTHONIOENCODING = %q, want utf-8", value)
	}
	if value, ok := environmentValue(environment, "PYTHONWARNINGS"); !ok || value != "ignore" {
		t.Errorf("child environment PYTHONWARNINGS = %q, want ignore", value)
	}
}

func defaultTrafilaturaOptions(pythonPath string) extract.TrafilaturaOptions {
	return extract.TrafilaturaOptions{
		PythonPath:     pythonPath,
		MaxOutputBytes: 1 << 20,
		Timeout:        10 * time.Second,
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func assertTrafilaturaMetadataString(t *testing.T, metadata map[string]any, key string, want string) {
	t.Helper()

	got, ok := metadata[key].(string)
	if !ok {
		t.Fatalf("metadata[%q] = %#v, want string %q", key, metadata[key], want)
	}
	if got != want {
		t.Fatalf("metadata[%q] = %q, want %q", key, got, want)
	}
}

func environmentValue(environment map[string]string, name string) (string, bool) {
	for key, value := range environment {
		if strings.EqualFold(key, name) {
			return value, true
		}
	}
	return "", false
}

func buildFakePython(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	sourcePath := filepath.Join(dir, "main.go")
	binaryPath := filepath.Join(dir, executableFileName("fake-python"))

	if err := os.WriteFile(sourcePath, []byte(fakePythonSource), 0o600); err != nil {
		t.Fatalf("write fake python source: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	//nolint:gosec // Test builds a controlled fake Python interpreter.
	cmd := exec.CommandContext(ctx, "go", "build", "-o", binaryPath, sourcePath)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build fake python: %v\n%s", err, output)
	}

	return binaryPath
}

func executableFileName(name string) string {
	if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(name), ".exe") {
		return name + ".exe"
	}
	return name
}

const fakePythonSource = `package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

type input struct {
	HTML string
	URL  string
}

func main() {
	if len(os.Args) != 4 || os.Args[1] != "-I" || os.Args[2] != "-c" || os.Args[3] == "" {
		fail("unexpected arguments")
	}

	payload, err := io.ReadAll(os.Stdin)
	if err != nil {
		fail("read stdin: " + err.Error())
	}
	var request input
	if err := json.Unmarshal(payload, &request); err != nil {
		fail("decode stdin: " + err.Error())
	}
	if request.HTML == "" {
		fail("missing html")
	}
	if request.URL == "" {
		fail("missing url")
	}

	switch {
	case strings.HasSuffix(request.URL, "/empty"):
		fmt.Fprintln(os.Stdout, "null")
	case strings.HasSuffix(request.URL, "/invalid"):
		fmt.Fprintln(os.Stdout, "{not-json")
	case strings.HasSuffix(request.URL, "/empty-stdout"):
		return
	case strings.HasSuffix(request.URL, "/text-non-string"):
		write(map[string]any{"title": "Invalid text", "text": 42})
	case strings.HasSuffix(request.URL, "/text-missing"):
		write(map[string]any{"title": "Missing text"})
	case strings.HasSuffix(request.URL, "/text-empty"):
		write(map[string]any{"title": "Empty text", "text": "   "})
	case strings.HasSuffix(request.URL, "/oversized"):
		fmt.Fprint(os.Stdout, strings.Repeat("X", 16*1024))
	case strings.HasSuffix(request.URL, "/fail-empty"):
		os.Exit(7)
	case strings.HasSuffix(request.URL, "/fail"):
		fmt.Fprint(os.Stderr, "stderr-start")
		fmt.Fprint(os.Stderr, strings.Repeat("E", 32*1024))
		fmt.Fprint(os.Stderr, "stderr-end")
		os.Exit(7)
	case strings.HasSuffix(request.URL, "/timeout"):
		time.Sleep(2 * time.Second)
		writeSuccess(request.URL)
	case strings.HasSuffix(request.URL, "/environment"):
		environment, err := json.Marshal(environmentMap())
		if err != nil {
			fail("encode environment: " + err.Error())
		}
		write(map[string]any{
			"title":  "Environment",
			"text":   string(environment),
			"source": request.URL,
		})
	default:
		writeSuccess(request.URL)
	}
}

func writeSuccess(source string) {
	write(map[string]any{
		"title":    "Trafilatura title",
		"text":     "Trafilatura body text from " + source,
		"author":   "Test Author",
		"hostname": "example.test",
		"source":   source,
		"excerpt":  "Short excerpt.",
	})
}

func write(value map[string]any) {
	if err := json.NewEncoder(os.Stdout).Encode(value); err != nil {
		fail("encode result: " + err.Error())
	}
}

func environmentMap() map[string]string {
	environment := map[string]string{}
	for _, entry := range os.Environ() {
		name, value, ok := strings.Cut(entry, "=")
		if ok {
			environment[name] = value
		}
	}
	return environment
}

func fail(message string) {
	fmt.Fprintln(os.Stderr, message)
	os.Exit(2)
}
`
