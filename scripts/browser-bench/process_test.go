package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestParseCPUTimeAndPSOutput(t *testing.T) {
	tests := []struct {
		raw  string
		want float64
	}{
		{raw: "00:00.50", want: 0.5},
		{raw: "01:02.50", want: 62.5},
		{raw: "1-02:03:04", want: 26*3600 + 3*60 + 4},
	}
	for _, tt := range tests {
		got, err := parseCPUTime(tt.raw)
		if err != nil {
			t.Fatalf("parseCPUTime(%q) error = %v", tt.raw, err)
		}
		if got != tt.want {
			t.Fatalf("parseCPUTime(%q) = %v, want %v", tt.raw, got, tt.want)
		}
	}
	if _, err := parseCPUTime("bad"); err == nil {
		t.Fatal("parseCPUTime(bad) error = nil, want failure")
	}
	rows := parsePSOutput("  10     1  1024 00:01.50\n  11    10  2048 00:02.00\nbroken line\n")
	if len(rows) != 2 || rows[0].PID != 10 || rows[0].PPID != 1 || rows[0].RSSBytes != 1024*1024 ||
		rows[1].PID != 11 || rows[1].CPUSeconds != 2 {
		t.Fatalf("parsePSOutput() = %#v", rows)
	}
}

func TestProcessTreeSamplerReadsCurrentProcess(t *testing.T) {
	sampler := startProcessSampler(os.Getpid(), 10*time.Millisecond)
	time.Sleep(35 * time.Millisecond)
	metrics := sampler.Stop()
	if metrics.LastErr != nil {
		t.Fatalf("process sampler error = %v", metrics.LastErr)
	}
	if metrics.PeakRSSBytes <= 0 {
		t.Fatalf("peak RSS = %d, want positive", metrics.PeakRSSBytes)
	}
}

func TestFixturePathAndVersionParsing(t *testing.T) {
	if got := fixtureCaseTable(); len(got) < 12 {
		t.Fatalf("fixture routes = %d, want at least 12", len(got))
	}
	if got := normalizeVersion("moli 1.1.35\nsecond"); got != "moli 1.1.35" {
		t.Fatalf("normalizeVersion() = %q", got)
	}
	if got := normalizeVersion("  \n "); got != "" {
		t.Fatalf("normalizeVersion(empty) = %q", got)
	}
	if !strings.Contains(strings.Join(fixtureRouteNames(), ","), "/iframe") {
		t.Fatalf("fixtureRouteNames() = %v, want /iframe", fixtureRouteNames())
	}
}
