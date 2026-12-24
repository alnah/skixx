package tools

import (
	"encoding/json"

	"github.com/alnah/skixx/internal/content"
)

// ToolName identifies an external executable managed by Skixx.
type ToolName string

// External tool names checked by doctor.
const (
	ToolYTDLP     ToolName = "yt-dlp"
	ToolFFmpeg    ToolName = "ffmpeg"
	ToolFFprobe   ToolName = "ffprobe"
	ToolPDFToText ToolName = "pdftotext"
	ToolPDFInfo   ToolName = "pdfinfo"
	ToolOCRMyPDF  ToolName = "ocrmypdf"
	ToolTesseract ToolName = "tesseract"
	ToolBrowser   ToolName = "browser"
	// ToolChromium is the legacy name of ToolBrowser. --tool chromium remains an input alias.
	ToolChromium    ToolName = ToolBrowser
	ToolTrafilatura ToolName = "trafilatura"
)

// AllToolNames lists every external tool the doctor can check, in probe order.
// It derives from the doctor tool specs so --tool accepts exactly what the
// doctor probes.
func AllToolNames() []ToolName {
	specs := requiredToolSpecs()
	names := make([]ToolName, 0, len(specs)+2)
	for _, spec := range specs {
		names = append(names, spec.name)
	}
	return append(names, ToolTrafilatura, ToolBrowser)
}

// ParseToolName returns the canonical tool name for name and reports whether
// name is a known external tool. Matching is exact: no trimming, no case
// folding.
func ParseToolName(name string) (ToolName, bool) {
	if name == "chromium" {
		return ToolBrowser, true
	}
	for _, tool := range AllToolNames() {
		if tool == ToolName(name) {
			return tool, true
		}
	}
	return "", false
}

// ToolSource describes where a tool path was found.
type ToolSource string

// Tool resolution sources, ordered by precedence where applicable.
const (
	SourceExplicitPath      ToolSource = "explicit_path"
	SourceEnvPath           ToolSource = "env_path"
	SourceToolsDir          ToolSource = "tools_dir"
	SourcePATH              ToolSource = "path"
	SourceRodManagedCache   ToolSource = "rod_managed_cache"
	SourceCommonInstallPath ToolSource = "common_install_path"
	SourceSkixxVenv         ToolSource = "skixx_venv"
)

// ToolState is the doctor status for one external dependency. OK means
// present, warning means present but degraded, and missing means unresolved.
type ToolState string

// Doctor status values.
const (
	StatusOK      ToolState = "ok"
	StatusMissing ToolState = "missing"
	StatusWarning ToolState = "warning"
)

// Platform identifies the target operating system for install hints.
type Platform struct {
	OS string
}

// ResolvedTool is an executable path with its resolution source.
type ResolvedTool struct {
	Name   ToolName   `json:"tool"`
	Path   string     `json:"path"`
	Source ToolSource `json:"source"`
}

// ToolStatus is one JSON doctor status entry. A missing tool has no Path,
// Source, or Version and carries a tool_missing warning; a present tool may
// carry warnings and, for tesseract, the missing languages in requested order.
type ToolStatus struct {
	Name             ToolName          `json:"tool"`
	Status           ToolState         `json:"status"`
	Path             string            `json:"path"`
	Source           ToolSource        `json:"source"`
	Version          string            `json:"version"`
	Warnings         []content.Warning `json:"warnings"`
	InstallHints     []string          `json:"install_hints"`
	MissingLanguages []string          `json:"missing_languages"`
}

// DoctorReport is the stable JSON document emitted by tools check. Tools keeps
// probe order. The ok and missing_required fields are derived from Tools at
// marshal time, so every construction path publishes the same status.
type DoctorReport struct {
	Type     string            `json:"type"`
	Tools    []ToolStatus      `json:"tools"`
	Warnings []content.Warning `json:"warnings"`
}

// doctorReportDocument is the JSON shape of DoctorReport: report fields plus
// the status derived from Tools.
type doctorReportDocument struct {
	Type            string            `json:"type"`
	OK              bool              `json:"ok"`
	MissingRequired []ToolName        `json:"missing_required"`
	Tools           []ToolStatus      `json:"tools"`
	Warnings        []content.Warning `json:"warnings"`
}

// MarshalJSON adds the derived ok and missing_required fields to the report,
// so a consumer reads the result from one document. Field order stays stable
// for golden output.
func (report DoctorReport) MarshalJSON() ([]byte, error) {
	return json.Marshal(doctorReportDocument{
		Type:            report.Type,
		OK:              report.OK(),
		MissingRequired: report.MissingRequired(),
		Tools:           report.Tools,
		Warnings:        report.Warnings,
	})
}
