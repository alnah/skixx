//nolint:lll // Test fixtures and table assertions keep explicit one-line cases.
package pdf2txt

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/tools"
)

func TestReadTextFileAndTruncateAtWordBranches(t *testing.T) {
	if _, err := readTextFile(filepath.Join(t.TempDir(), "missing"), 0); err == nil {
		t.Fatal("readTextFile(missing) error = nil, want error")
	}
	path := filepath.Join(t.TempDir(), "text.txt")
	if err := os.WriteFile(path, []byte("  hello world  "), 0o600); err != nil {
		t.Fatalf("write text fixture: %v", err)
	}
	got, err := readTextFile(path, 0)
	if err != nil || got.Text != "hello world" || got.Truncated {
		t.Fatalf("readTextFile(uncapped) = (%#v, %v), want trimmed full text", got, err)
	}
	got, err = readTextFile(path, 8)
	if err != nil || got.Text != "hello" || !got.Truncated {
		t.Fatalf("readTextFile(capped) = (%#v, %v), want hello truncated", got, err)
	}
	if got := truncateAtWord("hello", 0); got != "" {
		t.Fatalf("truncateAtWord(0) = %q, want empty", got)
	}
	if got := truncateAtWord("ééé", 2); got != "é" {
		t.Fatalf("truncateAtWord(utf8) = %q, want é", got)
	}
	if got := truncateAtWord("hello", 100); got != "hello" {
		t.Fatalf("truncateAtWord(short) = %q, want hello", got)
	}
}

type coveragePDFRunner struct {
	result tools.Result
	err    error
}

func (runner *coveragePDFRunner) Run(context.Context, tools.Command) (tools.Result, error) {
	return runner.result, runner.err
}

func TestPDFToolCommandErrorBranches(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	extractor := &Extractor{pdfToTextPath: "pdftotext", runner: &coveragePDFRunner{err: errors.New("run failed")}}
	if _, err := extractor.runPDFToText(context.Background(), "in.pdf", filepath.Join(t.TempDir(), "out.txt"), 0); err == nil {
		t.Fatal("runPDFToText(runner error) error = nil, want error")
	}

	extractor = &Extractor{pdfInfoPath: "pdfinfo", runner: &coveragePDFRunner{result: tools.Result{Stdout: []byte("Pages: 0\n")}}}
	if total, ok := extractor.documentPages(context.Background(), "in.pdf"); ok || total != 0 {
		t.Fatalf("documentPages(zero) = (%d, %v), want (0, false)", total, ok)
	}
	extractor.runner = &coveragePDFRunner{result: tools.Result{Stdout: []byte("no pages line")}}
	if total, ok := extractor.documentPages(context.Background(), "in.pdf"); ok || total != 0 {
		t.Fatalf("documentPages(unparsable) = (%d, %v), want (0, false)", total, ok)
	}
	extractor.runner = &coveragePDFRunner{result: tools.Result{Stdout: []byte("Pages: 3\n")}}
	if total, ok := extractor.documentPages(context.Background(), "in.pdf"); !ok || total != 3 {
		t.Fatalf("documentPages(valid) = (%d, %v), want (3, true)", total, ok)
	}

	extractor = &Extractor{pdfInfoPath: "pdfinfo", runner: &coveragePDFRunner{}}
	extractor.toolsDir = filepath.Join(t.TempDir(), "missing")
	if total, ok := extractor.documentPages(context.Background(), "in.pdf"); ok || total != 0 {
		t.Fatalf("documentPages(missing tool) = (%d, %v), want (0, false)", total, ok)
	}
	if path, err := extractor.toolPath(context.Background(), tools.ToolPDFInfo, "explicit-pdfinfo", "PDFINFO_PATH"); err != nil || path != "explicit-pdfinfo" {
		t.Fatalf("toolPath(explicit) = (%q, %v), want explicit-pdfinfo", path, err)
	}

	extractor = &Extractor{tesseractPath: "tesseract", ocrMyPDFPath: "ocrmypdf", runner: &coveragePDFRunner{err: errors.New("ocr failed")}}
	if err := extractor.runOCRMyPDF(context.Background(), "in.pdf", "out.pdf"); err == nil || !strings.Contains(err.Error(), "run ocrmypdf") {
		t.Fatalf("runOCRMyPDF(error) = %v, want run error", err)
	}
	extractor = &Extractor{runner: &coveragePDFRunner{}}
	if err := extractor.runOCRMyPDF(context.Background(), "in.pdf", "out.pdf"); err == nil {
		t.Fatal("runOCRMyPDF(missing tools) error = nil, want error")
	}
}
