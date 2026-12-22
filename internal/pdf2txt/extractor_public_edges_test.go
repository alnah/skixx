package pdf2txt_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/content"
	"github.com/alnah/skixx/internal/pdf2txt"
	"github.com/alnah/skixx/internal/tools"
)

type pdfRunner struct {
	handler func(tools.Command) (tools.Result, error)
}

func (runner pdfRunner) Run(_ context.Context, command tools.Command) (tools.Result, error) {
	return runner.handler(command)
}

func TestExtractReadsAndTruncatesTextOutput(t *testing.T) {
	input := writePDFInput(t)
	tests := []struct {
		name          string
		content       string
		maxTextBytes  int64
		wantText      string
		wantTruncated bool
	}{
		{name: "uncapped trimmed", content: "  hello world  ", wantText: "hello world"},
		{name: "word boundary", content: "  hello world  ", maxTextBytes: 8, wantText: "hello", wantTruncated: true},
		{name: "utf8 boundary", content: "ééé", maxTextBytes: 2, wantText: "é", wantTruncated: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := pdfRunner{handler: func(command tools.Command) (tools.Result, error) {
				output := command.Args[len(command.Args)-1]
				if err := os.WriteFile(output, []byte(tt.content), 0o600); err != nil {
					return tools.Result{}, err
				}
				return tools.Result{}, nil
			}}
			extractor := pdf2txt.New(pdf2txt.Options{
				Runner:        runner,
				PDFToTextPath: "pdftotext",
				TempDir:       t.TempDir(),
				MaxTextBytes:  tt.maxTextBytes,
			})
			item, err := extractor.Extract(context.Background(), input)
			if err != nil {
				t.Fatalf("Extract() error = %v, want nil", err)
			}
			if item.Text != tt.wantText || item.Truncated != tt.wantTruncated {
				t.Fatalf("Extract() = (%q, truncated=%v), want (%q, %v)",
					item.Text, item.Truncated, tt.wantText, tt.wantTruncated)
			}
			if tt.wantTruncated && !slices.Contains(item.Warnings, content.WarningTruncated) {
				t.Fatalf("Extract() warnings = %v, want truncated warning", item.Warnings)
			}
		})
	}

	extractor := pdf2txt.New(pdf2txt.Options{
		Runner:        pdfRunner{handler: func(tools.Command) (tools.Result, error) { return tools.Result{}, nil }},
		PDFToTextPath: "pdftotext",
		TempDir:       t.TempDir(),
	})
	if _, err := extractor.Extract(context.Background(), input); err == nil {
		t.Fatal("Extract(missing text output) error = nil, want error")
	}
}

func TestExtractPDFInfoBranches(t *testing.T) {
	input := writePDFInput(t)
	tests := []struct {
		name       string
		pages      string
		wantPages  any
		toolAbsent bool
	}{
		{name: "zero pages", pages: "Pages: 0\n"},
		{name: "unparsable", pages: "no pages line"},
		{name: "valid", pages: "Pages: 3\n", wantPages: 3},
		{name: "missing tool", toolAbsent: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := pdfRunner{handler: func(command tools.Command) (tools.Result, error) {
				if command.Tool == tools.ToolPDFInfo {
					return tools.Result{Stdout: []byte(tt.pages)}, nil
				}
				output := command.Args[len(command.Args)-1]
				if err := os.WriteFile(output, []byte("Searchable text for page range."), 0o600); err != nil {
					return tools.Result{}, err
				}
				return tools.Result{}, nil
			}}
			options := pdf2txt.Options{
				Runner:        runner,
				PDFToTextPath: "pdftotext",
				PDFInfoPath:   "pdfinfo",
				TempDir:       t.TempDir(),
				FirstPage:     1,
				LastPage:      1,
			}
			if tt.toolAbsent {
				options.PDFInfoPath = ""
				options.ToolsDir = filepath.Join(t.TempDir(), "missing")
			}
			item, err := pdf2txt.New(options).Extract(context.Background(), input)
			if err != nil {
				t.Fatalf("Extract() error = %v, want nil", err)
			}
			if got := item.Metadata["pages_total"]; got != tt.wantPages {
				t.Fatalf("Extract() pages_total = %v, want %v", got, tt.wantPages)
			}
		})
	}
}

func TestExtractToolCommandErrors(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	input := writePDFInput(t)
	runnerErr := errors.New("runner failed")
	extractor := pdf2txt.New(pdf2txt.Options{
		Runner: pdfRunner{handler: func(tools.Command) (tools.Result, error) {
			return tools.Result{}, runnerErr
		}},
		PDFToTextPath: "pdftotext",
		TempDir:       t.TempDir(),
	})
	if _, err := extractor.Extract(context.Background(), input); err == nil {
		t.Fatal("Extract(pdftotext runner error) error = nil, want error")
	}

	ocrExtractor := pdf2txt.New(pdf2txt.Options{
		Runner: pdfRunner{handler: func(command tools.Command) (tools.Result, error) {
			switch command.Tool {
			case tools.ToolPDFToText:
				output := command.Args[len(command.Args)-1]
				if err := os.WriteFile(output, nil, 0o600); err != nil {
					return tools.Result{}, err
				}
				return tools.Result{}, nil
			case tools.ToolOCRMyPDF:
				return tools.Result{}, runnerErr
			default:
				return tools.Result{}, nil
			}
		}},
		PDFToTextPath: "pdftotext",
		OCRMyPDFPath:  "ocrmypdf",
		TesseractPath: "tesseract",
		TempDir:       t.TempDir(),
		OCRAllowed:    true,
	})
	if _, err := ocrExtractor.Extract(context.Background(), input); err == nil ||
		!strings.Contains(err.Error(), "run ocrmypdf") {
		t.Fatalf("Extract(ocrmypdf error) error = %v, want run ocrmypdf", err)
	}

	missingOCR := pdf2txt.New(pdf2txt.Options{
		Runner: pdfRunner{handler: func(command tools.Command) (tools.Result, error) {
			output := command.Args[len(command.Args)-1]
			return tools.Result{}, os.WriteFile(output, nil, 0o600)
		}},
		PDFToTextPath: "pdftotext",
		TempDir:       t.TempDir(),
		ToolsDir:      filepath.Join(t.TempDir(), "missing"),
		OCRAllowed:    true,
	})
	if _, err := missingOCR.Extract(context.Background(), input); err == nil {
		t.Fatal("Extract(missing OCR tools) error = nil, want error")
	}
}

func TestExtractRejectsUnusableTempDir(t *testing.T) {
	input := writePDFInput(t)
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("write temp dir blocker: %v", err)
	}
	extractor := pdf2txt.New(pdf2txt.Options{
		Runner:        pdfRunner{handler: func(tools.Command) (tools.Result, error) { return tools.Result{}, nil }},
		PDFToTextPath: "pdftotext",
		TempDir:       blocker,
	})
	if _, err := extractor.Extract(context.Background(), input); err == nil {
		t.Fatal("Extract(file temp dir) error = nil, want error")
	}
}

func writePDFInput(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "input.pdf")
	if err := os.WriteFile(path, []byte("%PDF-1.4"), 0o600); err != nil {
		t.Fatalf("write PDF input: %v", err)
	}
	return path
}
