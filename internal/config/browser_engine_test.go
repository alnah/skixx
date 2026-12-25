package config_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/config"
)

func TestLoadFileAcceptsBrowserEngineAndRecordsPresence(t *testing.T) {
	for _, engine := range []string{"moli", "obscura", "chrome"} {
		t.Run(engine, func(t *testing.T) {
			got, err := config.LoadFile(writeConfigFile(t, `{"browser":{"engine":"`+engine+`"}}`))
			if err != nil {
				t.Fatalf("LoadFile(engine=%s) error = %v", engine, err)
			}
			if gotEngine := stringField(t, got.Browser, "Engine"); gotEngine != engine {
				t.Fatalf("Browser.Engine = %q, want %q", gotEngine, engine)
			}
			if !boolField(t, got.Presence, "BrowserEngine") {
				t.Fatal("Presence.BrowserEngine = false, want true")
			}
		})
	}
}

func TestLoadFileRejectsUnknownBrowserEngine(t *testing.T) {
	tests := []struct {
		body     string
		wantPart string
	}{
		{body: `{"browser":{"engine":"firefox"}}`, wantPart: "unsupported value"},
		{body: `{"browser":{"engine":""}}`, wantPart: "unsupported value"},
		{body: `{"browser":{"engine":7}}`, wantPart: "parse JSON config browser.engine"},
	}
	for _, tt := range tests {
		_, err := config.LoadFile(writeConfigFile(t, tt.body))
		if err == nil {
			t.Fatalf("LoadFile(%s) error = nil, want browser.engine error", tt.body)
		}
		if !strings.Contains(err.Error(), "browser.engine") {
			t.Fatalf("LoadFile(%s) error = %v, want browser.engine context", tt.body, err)
		}
		if !strings.Contains(err.Error(), tt.wantPart) {
			t.Fatalf("LoadFile(%s) error = %v, want %q", tt.body, err, tt.wantPart)
		}
	}
}

func TestMergeFileConfigAppliesBrowserEngineUnlessFlagSet(t *testing.T) {
	loaded, err := config.LoadFile(writeConfigFile(t, `{"browser":{"engine":"moli"}}`))
	if err != nil {
		t.Fatalf("LoadFile() error = %v", err)
	}

	base := config.RuntimeConfig{}
	setStringField(t, &base, "BrowserEngine", "chrome")

	merged, applied := config.MergeFileConfig(base, loaded, config.FieldSet{})
	if got := stringField(t, merged, "BrowserEngine"); got != "moli" {
		t.Fatalf("merged.BrowserEngine = %q, want moli", got)
	}
	if !boolField(t, applied, "BrowserEngine") {
		t.Fatal("applied.BrowserEngine = false, want true")
	}

	flags := config.FieldSet{}
	setBoolField(t, &flags, "BrowserEngine", true)
	merged, applied = config.MergeFileConfig(base, loaded, flags)
	if got := stringField(t, merged, "BrowserEngine"); got != "chrome" {
		t.Fatalf("merged.BrowserEngine with flag = %q, want chrome", got)
	}
	if boolField(t, applied, "BrowserEngine") {
		t.Fatal("applied.BrowserEngine with flag = true, want false")
	}
}

func TestLoadFromEnvReadsEngineBrowserBinSettings(t *testing.T) {
	t.Setenv("SKIXX_BROWSER_BIN", "/tmp/skixx-browser")
	t.Setenv("ROD_BROWSER_BIN", "/tmp/rod-browser")

	_, settings, err := config.LoadFromEnv(nil)
	if err != nil {
		t.Fatalf("LoadFromEnv() error = %v", err)
	}
	if got := stringField(t, settings, "SkixxBrowserBin"); got != "/tmp/skixx-browser" {
		t.Fatalf("EnvironmentSettings.SkixxBrowserBin = %q, want SKIXX_BROWSER_BIN", got)
	}
	if got := stringField(t, settings, "RodBrowserBin"); got != "/tmp/rod-browser" {
		t.Fatalf("EnvironmentSettings.RodBrowserBin = %q, want ROD_BROWSER_BIN", got)
	}
}

func stringField(t *testing.T, value any, name string) string {
	t.Helper()
	field := reflect.ValueOf(value).FieldByName(name)
	if !field.IsValid() || field.Kind() != reflect.String {
		t.Fatalf("%T missing string field %s", value, name)
	}
	return field.String()
}

func boolField(t *testing.T, value any, name string) bool {
	t.Helper()
	field := reflect.ValueOf(value).FieldByName(name)
	if !field.IsValid() || field.Kind() != reflect.Bool {
		t.Fatalf("%T missing bool field %s", value, name)
	}
	return field.Bool()
}

func setStringField(t *testing.T, target any, name string, value string) {
	t.Helper()
	field := reflect.ValueOf(target).Elem().FieldByName(name)
	if !field.IsValid() || !field.CanSet() || field.Kind() != reflect.String {
		t.Fatalf("%T missing settable string field %s", target, name)
	}
	field.SetString(value)
}

func setBoolField(t *testing.T, target any, name string, value bool) {
	t.Helper()
	field := reflect.ValueOf(target).Elem().FieldByName(name)
	if !field.IsValid() || !field.CanSet() || field.Kind() != reflect.Bool {
		t.Fatalf("%T missing settable bool field %s", target, name)
	}
	field.SetBool(value)
}
