package tools_test

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/alnah/skixx/internal/tools"
)

func TestDoctorProbesOnlySelectedRequiredTools(t *testing.T) {
	toolsDir := t.TempDir()
	for _, name := range []string{"yt-dlp", "tesseract"} {
		fakeExecutablePath(t, toolsDir, name)
	}
	runner := newFakeDoctorRunner()

	t.Setenv("PATH", isolatedPATH(t))
	t.Setenv("ROD_BROWSER_BIN", "")

	report, err := tools.Doctor(context.Background(), tools.DoctorOptions{
		ToolsDir:                   toolsDir,
		RequiredTesseractLanguages: []string{"eng", "fra"},
		OnlyTools:                  []tools.ToolName{tools.ToolTesseract, tools.ToolYTDLP},
		Runner:                     runner,
	})
	if err != nil {
		t.Fatalf("run doctor with selected required tools: %v", err)
	}

	want := []string{"tesseract", "yt-dlp"}
	if got := sortedReportToolNames(report.Tools); !slices.Equal(got, want) {
		t.Fatalf("report tools = %v, want only %v", got, want)
	}
	if got := sortedProbedToolNames(runner.commands); !slices.Equal(got, want) {
		t.Fatalf("probed tools = %v, want only %v", got, want)
	}
}

func TestDoctorProbesOnlySelectedStandaloneTools(t *testing.T) {
	browserPath := fakeExecutablePath(t, filepath.Join(t.TempDir(), "browser"), "chromium")
	pythonPath := fakeExecutablePath(t, t.TempDir(), "python3")
	runner := newFakeDoctorRunner()

	t.Setenv("PATH", isolatedPATH(t))
	t.Setenv("ROD_BROWSER_BIN", browserPath)
	t.Setenv("SKIXX_TRAFILATURA_PYTHON", pythonPath)

	report, err := tools.Doctor(context.Background(), tools.DoctorOptions{
		OnlyTools: []tools.ToolName{tools.ToolTrafilatura, tools.ToolChromium},
		Runner:    runner,
	})
	if err != nil {
		t.Fatalf("run doctor with selected standalone tools: %v", err)
	}

	want := []string{"browser", "trafilatura"}
	if got := sortedReportToolNames(report.Tools); !slices.Equal(got, want) {
		t.Fatalf("report tools = %v, want only %v", got, want)
	}
	if got := sortedProbedToolNames(runner.commands); !slices.Equal(got, want) {
		t.Fatalf("probed tools = %v, want only %v", got, want)
	}
}

func TestDoctorWithoutToolFilterProbesEveryTool(t *testing.T) {
	toolsDir := t.TempDir()
	installFakeRequiredTools(t, toolsDir)
	browserPath := fakeExecutablePath(t, filepath.Join(t.TempDir(), "browser"), "chromium")
	pythonPath := fakeExecutablePath(t, t.TempDir(), "python3")
	runner := newFakeDoctorRunner()

	t.Setenv("PATH", isolatedPATH(t))
	t.Setenv("ROD_BROWSER_BIN", browserPath)
	t.Setenv("SKIXX_TRAFILATURA_PYTHON", pythonPath)

	report, err := tools.Doctor(context.Background(), tools.DoctorOptions{
		ToolsDir:                   toolsDir,
		RequiredTesseractLanguages: []string{"eng", "fra"},
		Runner:                     runner,
	})
	if err != nil {
		t.Fatalf("run doctor without tool filter: %v", err)
	}

	want := []string{
		"browser",
		"ffmpeg",
		"ffprobe",
		"ocrmypdf",
		"pdftotext",
		"tesseract",
		"trafilatura",
		"yt-dlp",
	}
	if got := sortedReportToolNames(report.Tools); !slices.Equal(got, want) {
		t.Fatalf("report tools = %v, want every tool %v", got, want)
	}
	if got := sortedProbedToolNames(runner.commands); !slices.Equal(got, want) {
		t.Fatalf("probed tools = %v, want every tool %v", got, want)
	}
}

func sortedReportToolNames(statuses []tools.ToolStatus) []string {
	names := make([]string, 0, len(statuses))
	for _, status := range statuses {
		names = append(names, string(status.Name))
	}
	slices.Sort(names)
	return names
}

func sortedProbedToolNames(commands []tools.Command) []string {
	names := make([]string, 0, len(commands))
	for _, command := range commands {
		names = append(names, string(command.Tool))
	}
	slices.Sort(names)
	return slices.Compact(names)
}
