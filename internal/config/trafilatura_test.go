package config_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/config"
)

func TestLoadFromEnvReadsTrafilaturaPythonWithoutLoggingPath(t *testing.T) {
	pythonPath := "/tmp/skixx-test-trafilatura-python"
	t.Setenv("SKIXX_TRAFILATURA_PYTHON", pythonPath)

	var logOutput bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logOutput, &slog.HandlerOptions{Level: slog.LevelDebug}))

	_, settings, err := config.LoadFromEnv(logger)
	if err != nil {
		t.Fatalf("load settings from env: %v", err)
	}
	if settings.TrafilaturaPython != pythonPath {
		t.Fatalf(
			"TrafilaturaPython = %q, want SKIXX_TRAFILATURA_PYTHON value",
			settings.TrafilaturaPython,
		)
	}

	logs := logOutput.String()
	if strings.Contains(logs, pythonPath) {
		t.Fatalf("logs expose Trafilatura Python path in %q", logs)
	}
	if !strings.Contains(logs, "trafilatura_python_set=true") {
		t.Fatalf("logs = %q, want trafilatura_python_set presence flag", logs)
	}
}
