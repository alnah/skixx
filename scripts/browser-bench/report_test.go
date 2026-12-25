package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPercentileNearestRank(t *testing.T) {
	tests := []struct {
		name   string
		values []float64
		pct    float64
		want   float64
	}{
		{name: "empty", values: nil, pct: 50, want: 0},
		{name: "single", values: []float64{42}, pct: 95, want: 42},
		{name: "p50 odd", values: []float64{5, 1, 3, 2, 4}, pct: 50, want: 3},
		{name: "p95 upper", values: []float64{5, 1, 3, 2, 4}, pct: 95, want: 5},
		{name: "p0", values: []float64{1, 2, 3, 4}, pct: 0, want: 1},
		{name: "p100", values: []float64{1, 2, 3, 4}, pct: 100, want: 4},
		{name: "p50 even", values: []float64{100, 200, 300, 400}, pct: 50, want: 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := percentile(tt.values, tt.pct); got != tt.want {
				t.Fatalf("percentile(%v, %v) = %v, want %v", tt.values, tt.pct, got, tt.want)
			}
		})
	}
}

func TestSummarizeCommandRecordsMetricsAndErrors(t *testing.T) {
	pss1 := int64(500)
	pss2 := int64(700)
	run := func(duration time.Duration, rss int64, cpu float64) commandRun {
		return commandRun{
			Matched: true, Duration: duration, ErrorCode: "ok",
			PeakRSSBytes: rss, CPUSeconds: cpu,
		}
	}
	first := run(100*time.Millisecond, 1000, 0.1)
	first.PeakPSSBytes = &pss1
	first.ArtifactBytes = 10
	first.ArtifactSHA256 = "hash-1"
	second := run(400*time.Millisecond, 1400, 0.2)
	second.PeakPSSBytes = &pss2
	second.ArtifactBytes = 12
	second.ArtifactSHA256 = "hash-2"
	runs := []commandRun{
		first, second,
		run(200*time.Millisecond, 1200, 0.3),
		run(300*time.Millisecond, 1300, 0.4),
	}
	report := summarizeCommand("web_fetch_render", "success", runs)
	assertSummaryCounts(t, report)
	assertSummaryMetrics(t, report)
	assertSummaryArtifact(t, report)
	assertReportJSON(t, report)
}

func assertSummaryCounts(t *testing.T, report CommandReport) {
	t.Helper()
	if report.Repetitions != 4 || report.SuccessRate != 1 {
		t.Fatalf("report repetitions/success = %d/%v, want 4/1", report.Repetitions, report.SuccessRate)
	}
	if report.ErrorCodes["ok"] != 4 {
		t.Fatalf("report error codes = %#v, want ok count 4", report.ErrorCodes)
	}
}

func assertSummaryMetrics(t *testing.T, report CommandReport) {
	t.Helper()
	if report.P50MS != 200 || report.P95MS != 400 {
		t.Fatalf("report p50/p95 = %v/%v, want 200/400", report.P50MS, report.P95MS)
	}
	if report.PeakRSSBytes != 1400 || report.PeakPSSBytes == nil || *report.PeakPSSBytes != 700 {
		t.Fatalf("report peak rss/pss = %d/%v, want 1400/700", report.PeakRSSBytes, report.PeakPSSBytes)
	}
	if report.CPUSeconds != 1.0 || report.RSSDeltaBytes != 300 {
		t.Fatalf("report cpu/delta = %v/%d, want 1.0/300", report.CPUSeconds, report.RSSDeltaBytes)
	}
}

func assertSummaryArtifact(t *testing.T, report CommandReport) {
	t.Helper()
	if report.ArtifactBytes != 10 || report.ArtifactSHA256 != "hash-1" {
		t.Fatalf("report artifact = %d/%q, want 10/hash-1", report.ArtifactBytes, report.ArtifactSHA256)
	}
}

func assertReportJSON(t *testing.T, report CommandReport) {
	t.Helper()
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal report: %v", err)
	}
	for _, key := range []string{`"p50_ms":200`, `"p95_ms":400`, `"peak_pss_bytes":700`, `"error_codes"`} {
		if !strings.Contains(string(encoded), key) {
			t.Fatalf("report JSON missing %s: %s", key, encoded)
		}
	}
}

func TestSummarizeExpectedCapabilityError(t *testing.T) {
	runs := []commandRun{
		{Matched: true, Duration: 10 * time.Millisecond, ErrorCode: "browser_capability_unsupported"},
		{Matched: false, Duration: 20 * time.Millisecond, ErrorCode: "command_failed"},
	}
	report := summarizeCommand("browser_metadata", "browser_capability_unsupported", runs)
	if report.SuccessRate != 0.5 || report.ErrorCodes["browser_capability_unsupported"] != 1 ||
		report.ErrorCodes["command_failed"] != 1 {
		t.Fatalf("report = %#v, want half matched capability error", report)
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal report: %v", err)
	}
	if !strings.Contains(string(encoded), `"peak_pss_bytes":null`) {
		t.Fatalf("report JSON = %s, want null peak_pss_bytes", encoded)
	}
}

func TestParseErrorDocument(t *testing.T) {
	raw := `{"type":"error","error":{"code":"browser_capability_unsupported",` +
		`"message":"no","hint":"use moli"}}`
	code, hint, err := parseErrorDocument([]byte(raw))
	if err != nil {
		t.Fatalf("parseErrorDocument() error = %v", err)
	}
	if code != "browser_capability_unsupported" || hint != "use moli" {
		t.Fatalf("parseErrorDocument() = %q/%q, want code/hint", code, hint)
	}
	for _, sample := range []string{`not json`, `{"type":"error"}`, `{"type":"error","error":{"code":""}}`} {
		if _, _, parseErr := parseErrorDocument([]byte(sample)); parseErr == nil {
			t.Fatalf("parseErrorDocument(%q) error = nil, want failure", sample)
		}
	}
}

func TestHashFileAndDirectorySize(t *testing.T) {
	dir := t.TempDir()
	artifact := filepath.Join(dir, "artifact.bin")
	data := []byte("skixx-benchmark")
	if err := os.WriteFile(artifact, data, 0o600); err != nil {
		t.Fatalf("write artifact: %v", err)
	}
	digest := sha256.Sum256(data)
	gotHash, gotSize, err := hashFile(artifact)
	if err != nil {
		t.Fatalf("hashFile() error = %v", err)
	}
	if gotHash != hex.EncodeToString(digest[:]) || gotSize != int64(len(data)) {
		t.Fatalf("hashFile() = %q/%d, want sha/size", gotHash, gotSize)
	}
	if _, _, missingErr := hashFile(filepath.Join(dir, "missing")); missingErr == nil {
		t.Fatal("hashFile(missing) error = nil, want failure")
	}
	if writeErr := os.WriteFile(filepath.Join(dir, "second"), []byte("12345"), 0o600); writeErr != nil {
		t.Fatalf("write second: %v", writeErr)
	}
	size, err := directorySize(dir)
	if err != nil {
		t.Fatalf("directorySize() error = %v", err)
	}
	if size != int64(len(data)+5) {
		t.Fatalf("directorySize() = %d, want %d", size, len(data)+5)
	}
	if _, missingErr := directorySize(filepath.Join(dir, "missing")); missingErr == nil {
		t.Fatal("directorySize(missing) error = nil, want failure")
	}
}

func TestWriteReport(t *testing.T) {
	dir := t.TempDir()
	command := summarizeCommand("web_fetch", "success", []commandRun{
		{Matched: true, ErrorCode: "ok", Duration: time.Millisecond},
	})
	report := Report{
		Version: reportVersion, Runs: 2, Isolation: "host", Mode: "interactive",
		Host: HostInfo{OS: "darwin", Arch: "arm64"},
		Engines: []EngineReport{{
			Engine: "moli", Version: "1.1.35", BinarySizeBytes: 10,
			Commands: []CommandReport{command},
		}},
	}
	output := filepath.Join(dir, "report.json")
	if err := writeReport(output, report); err != nil {
		t.Fatalf("writeReport(file) error = %v", err)
	}
	raw, err := os.ReadFile(output) //nolint:gosec // Test reads report under t.TempDir.
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	var decoded Report
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if decoded.Version != reportVersion || len(decoded.Engines) != 1 || decoded.Engines[0].Engine != "moli" {
		t.Fatalf("decoded report = %#v", decoded)
	}
	var buffer bytes.Buffer
	if err := writeReport("", report, &buffer); err != nil {
		t.Fatalf("writeReport(stdout) error = %v", err)
	}
	if !strings.Contains(buffer.String(), `"engine": "moli"`) {
		t.Fatalf("stdout report = %q", buffer.String())
	}
	if err := writeReport(filepath.Join(dir, "missing", "report.json"), report); err == nil {
		t.Fatal("writeReport(missing dir) error = nil, want failure")
	}
}
