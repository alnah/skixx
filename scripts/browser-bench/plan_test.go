package main

import (
	"reflect"
	"testing"

	"github.com/alnah/skixx/internal/browser"
)

func TestBenchmarkCasePlansMatchEngineCapabilities(t *testing.T) {
	moli := benchmarkPlans(browser.EngineMoli)
	obscura := benchmarkPlans(browser.EngineObscura)
	chrome := benchmarkPlans(browser.EngineChrome)
	if len(moli) == 0 || !reflect.DeepEqual(moli, chrome) {
		t.Fatalf("moli/chrome plans = %#v/%#v, want equal", moli, chrome)
	}
	wantNames := []string{
		"web_fetch", "web_fetch_render", "browser_page_open", "browser_screenshot",
		"browser_pdf", "browser_metadata", "browser_accessibility", "browser_interaction",
		"browser_download",
	}
	gotNames := make([]string, 0, len(moli))
	for _, plan := range moli {
		gotNames = append(gotNames, plan.Name)
	}
	if !reflect.DeepEqual(gotNames, wantNames) {
		t.Fatalf("plan names = %v, want %v", gotNames, wantNames)
	}
	obscuraExpected := map[string]string{
		"web_fetch": "egress_blocked", "web_fetch_render": "success", "browser_screenshot": "success",
		"browser_pdf": "success", "browser_page_open": "browser_capability_unsupported",
		"browser_metadata":      "browser_capability_unsupported",
		"browser_accessibility": "browser_capability_unsupported",
		"browser_interaction":   "browser_capability_unsupported",
		"browser_download":      "browser_capability_unsupported",
	}
	for _, plan := range obscura {
		if want := obscuraExpected[plan.Name]; plan.Expected != want {
			t.Fatalf("obscura plan %s expected = %q, want %q", plan.Name, plan.Expected, want)
		}
	}
	moliExpected := map[string]string{
		"web_fetch": "egress_blocked", "browser_metadata": "egress_blocked",
		"web_fetch_render": "success", "browser_page_open": "success",
	}
	for _, plan := range moli {
		if want, ok := moliExpected[plan.Name]; ok && plan.Expected != want {
			t.Fatalf("moli plan %s expected = %q, want %q", plan.Name, plan.Expected, want)
		}
	}
}

func TestParseOptionsValidationAndEngineList(t *testing.T) {
	options, err := parseOptions([]string{
		"--skixx", "/tmp/skixx", "--engines", "moli,chrome", "--runs", "3",
		"--output", "/tmp/report.json", "--moli-bin", "/tmp/moli",
	})
	if err != nil {
		t.Fatalf("parseOptions() error = %v", err)
	}
	if options.Runs != 3 || len(options.Engines) != 2 || options.Engines[1] != browser.EngineChrome {
		t.Fatalf("options = %#v", options)
	}
	for _, args := range [][]string{
		{"--runs", "0"},
		{"--engines", "safari"},
		{"--engines", ""},
	} {
		if _, err := parseOptions(args); err == nil {
			t.Fatalf("parseOptions(%v) error = nil, want failure", args)
		}
	}
}
