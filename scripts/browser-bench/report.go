package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const reportVersion = 1

// Report is the JSON benchmark report emitted by the benchmark driver.
type Report struct {
	Version     int            `json:"version"`
	GeneratedAt string         `json:"generated_at"`
	Runs        int            `json:"runs"`
	Isolation   string         `json:"isolation"`
	Mode        string         `json:"mode"`
	Host        HostInfo       `json:"host"`
	FixtureHost string         `json:"fixture_host"`
	Engines     []EngineReport `json:"engines"`
	Notes       []string       `json:"notes,omitempty"`
}

// HostInfo identifies the benchmark platform without personal paths.
type HostInfo struct {
	OS   string `json:"os"`
	Arch string `json:"arch"`
}

// EngineReport contains measurements for one browser engine.
type EngineReport struct {
	Engine           string          `json:"engine"`
	Version          string          `json:"version,omitempty"`
	BinarySizeBytes  int64           `json:"binary_size_bytes"`
	Image            string          `json:"image,omitempty"`
	ImageSizeBytes   *int64          `json:"image_size_bytes"`
	ImageSizeNote    string          `json:"image_size_note,omitempty"`
	Isolation        string          `json:"isolation"`
	DaemonStartMS    float64         `json:"daemon_start_ms"`
	ColdStartMS      float64         `json:"cold_start_ms"`
	WarmStartMS      float64         `json:"warm_start_ms"`
	ProfileSizeBytes int64           `json:"profile_size_bytes"`
	Commands         []CommandReport `json:"commands"`
	Error            string          `json:"error,omitempty"`
}

// CommandReport summarizes repeated executions of one benchmark case.
type CommandReport struct {
	Name           string         `json:"name"`
	Expected       string         `json:"expected"`
	Repetitions    int            `json:"repetitions"`
	SuccessRate    float64        `json:"success_rate"`
	P50MS          float64        `json:"p50_ms"`
	P95MS          float64        `json:"p95_ms"`
	PeakRSSBytes   int64          `json:"peak_rss_bytes"`
	PeakPSSBytes   *int64         `json:"peak_pss_bytes"`
	CPUSeconds     float64        `json:"cpu_seconds"`
	ArtifactBytes  int64          `json:"artifact_bytes,omitempty"`
	ArtifactSHA256 string         `json:"artifact_sha256,omitempty"`
	ErrorCodes     map[string]int `json:"error_codes"`
	RSSDeltaBytes  int64          `json:"rss_delta_bytes"`
}

// commandRun is one observed command execution before aggregation.
type commandRun struct {
	Matched        bool
	Duration       time.Duration
	ErrorCode      string
	PeakRSSBytes   int64
	PeakPSSBytes   *int64
	CPUSeconds     float64
	ArtifactBytes  int64
	ArtifactSHA256 string
}

func percentile(values []float64, percent float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	if percent <= 0 {
		return sorted[0]
	}
	if percent >= 100 {
		return sorted[len(sorted)-1]
	}
	rank := int(math.Ceil(percent / 100 * float64(len(sorted))))
	rank = max(1, min(rank, len(sorted)))
	return sorted[rank-1]
}

func summarizeCommand(name, expected string, runs []commandRun) CommandReport {
	report := CommandReport{
		Name: name, Expected: expected, Repetitions: len(runs),
		ErrorCodes: make(map[string]int),
	}
	if len(runs) == 0 {
		return report
	}
	durations := make([]float64, 0, len(runs))
	matched := 0
	for index, run := range runs {
		durations = append(durations, float64(run.Duration)/float64(time.Millisecond))
		if run.Matched {
			matched++
		}
		code := run.ErrorCode
		if code == "" {
			code = "unknown"
		}
		report.ErrorCodes[code]++
		report.PeakRSSBytes = max(report.PeakRSSBytes, run.PeakRSSBytes)
		if run.PeakPSSBytes != nil {
			if report.PeakPSSBytes == nil || *run.PeakPSSBytes > *report.PeakPSSBytes {
				value := *run.PeakPSSBytes
				report.PeakPSSBytes = &value
			}
		}
		report.CPUSeconds += run.CPUSeconds
		if report.ArtifactSHA256 == "" && run.ArtifactSHA256 != "" {
			report.ArtifactSHA256 = run.ArtifactSHA256
			report.ArtifactBytes = run.ArtifactBytes
		}
		if index == 0 {
			report.RSSDeltaBytes = -run.PeakRSSBytes
		}
		if index == len(runs)-1 {
			report.RSSDeltaBytes += run.PeakRSSBytes
		}
	}
	report.SuccessRate = float64(matched) / float64(len(runs))
	report.P50MS = percentile(durations, 50)
	report.P95MS = percentile(durations, 95)
	return report
}

func parseErrorDocument(raw []byte) (string, string, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return "", "", errors.New("empty error document")
	}
	var document struct {
		Type  string `json:"type"`
		Error struct {
			Code string `json:"code"`
			Hint string `json:"hint"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		return "", "", fmt.Errorf("decode error document: %w", err)
	}
	if strings.TrimSpace(document.Error.Code) == "" {
		return "", "", errors.New("error document missing code")
	}
	return document.Error.Code, document.Error.Hint, nil
}

func hashFile(path string) (string, int64, error) {
	file, err := os.Open(path) //nolint:gosec // Artifact path is created under the benchmark temp directory.
	if err != nil {
		return "", 0, fmt.Errorf("open artifact %q: %w", path, err)
	}
	defer func() { _ = file.Close() }()
	digest := sha256.New()
	size, err := io.Copy(digest, file)
	if err != nil {
		return "", 0, fmt.Errorf("hash artifact %q: %w", path, err)
	}
	return hex.EncodeToString(digest.Sum(nil)), size, nil
}

func directorySize(root string) (int64, error) {
	var total int64
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, os.ErrNotExist) && path != root {
				return nil
			}
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		total += info.Size()
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("measure directory %q: %w", root, err)
	}
	return total, nil
}

func writeReport(outputPath string, report Report, writers ...io.Writer) error {
	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fmt.Errorf("encode benchmark report: %w", err)
	}
	encoded = append(encoded, '\n')
	if strings.TrimSpace(outputPath) == "" {
		writer := io.Writer(os.Stdout)
		if len(writers) > 0 && writers[0] != nil {
			writer = writers[0]
		}
		if _, err := writer.Write(encoded); err != nil {
			return fmt.Errorf("write benchmark report: %w", err)
		}
		return nil
	}
	//nolint:gosec // Report path is an explicit CLI argument and the file is not secret.
	if err := os.WriteFile(outputPath, encoded, 0o644); err != nil {
		return fmt.Errorf("write benchmark report %q: %w", outputPath, err)
	}
	return nil
}
