package tools_test

import (
	"testing"

	"github.com/alnah/skixx/internal/tools"
)

func TestAllToolNamesListsEverySupportedName(t *testing.T) {
	names := tools.AllToolNames()
	want := []tools.ToolName{
		tools.ToolYTDLP, tools.ToolFFmpeg, tools.ToolFFprobe, tools.ToolPDFToText,
		tools.ToolOCRMyPDF, tools.ToolTesseract, tools.ToolTrafilatura, tools.ToolChromium,
	}
	if len(names) != len(want) {
		t.Fatalf("AllToolNames() len = %d, want %d: %#v", len(names), len(want), names)
	}
	for index, name := range want {
		if names[index] != name {
			t.Fatalf("AllToolNames()[%d] = %q, want %q", index, names[index], name)
		}
	}
}

func TestParseToolNameIsExact(t *testing.T) {
	if tool, ok := tools.ParseToolName("ffmpeg"); !ok || tool != tools.ToolFFmpeg {
		t.Fatalf("ParseToolName(ffmpeg) = (%q, %v), want (ffmpeg, true)", tool, ok)
	}
	for _, raw := range []string{"", "FFmpeg", " ffmpeg", "unknown"} {
		if tool, ok := tools.ParseToolName(raw); ok || tool != "" {
			t.Errorf("ParseToolName(%q) = (%q, %v), want (\"\", false)", raw, tool, ok)
		}
	}
}
