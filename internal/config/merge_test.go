package config_test

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/alnah/skixx/internal/config"
	"github.com/alnah/skixx/internal/limits"
)

func TestMergeFileConfigAppliesPresentFieldsUnlessFlagSet(t *testing.T) {
	base := config.RuntimeConfig{
		BrowserBin: "/usr/bin/base-chrome",
		Limits: limits.Options{
			Timeout:   3 * time.Second,
			Limit:     3,
			MaxBytes:  3_000,
			Retries:   3,
			RetryBase: 300 * time.Millisecond,
			RetryMax:  3 * time.Second,
		},
	}
	file := config.FileConfig{
		Browser: config.BrowserConfig{Bin: "/opt/file-chrome"},
		Limits: limits.Options{
			Timeout:   7 * time.Second,
			Limit:     7,
			MaxBytes:  7_000,
			Retries:   7,
			RetryBase: 700 * time.Millisecond,
			RetryMax:  7 * time.Second,
		},
		Presence: allConfigFieldsPresent(),
	}

	tests := []struct {
		name        string
		file        config.FileConfig
		flags       config.FieldSet
		wantRuntime config.RuntimeConfig
		wantApplied config.FieldSet
	}{
		{
			name:        "applies every present file field without flags",
			file:        file,
			wantRuntime: config.RuntimeConfig{BrowserBin: file.Browser.Bin, Limits: file.Limits},
			wantApplied: allMergedFieldsApplied(),
		},
		{
			name:        "flags preserve base values",
			file:        file,
			flags:       allMergedFieldsApplied(),
			wantRuntime: base,
			wantApplied: config.FieldSet{},
		},
		{
			name: "explicit zero limit values are applied",
			file: config.FileConfig{
				Limits:   limits.Options{},
				Presence: config.FileConfigPresence{Limits: allLimitFieldsPresent()},
			},
			wantRuntime: config.RuntimeConfig{BrowserBin: base.BrowserBin, Limits: limits.Options{}},
			wantApplied: config.FieldSet{
				Timeout:   true,
				Limit:     true,
				MaxBytes:  true,
				Retries:   true,
				RetryBase: true,
				RetryMax:  true,
			},
		},
		{
			name: "marks exactly applied fields",
			file: config.FileConfig{
				Browser: config.BrowserConfig{Bin: "/opt/partial-chrome"},
				Limits: limits.Options{
					MaxBytes: 42,
					RetryMax: 4 * time.Second,
				},
				Presence: config.FileConfigPresence{
					BrowserBin: true,
					Limits: config.LimitsConfigPresence{
						MaxBytes: true,
						RetryMax: true,
					},
				},
			},
			wantRuntime: config.RuntimeConfig{
				BrowserBin: "/opt/partial-chrome",
				Limits: limits.Options{
					Timeout:   base.Limits.Timeout,
					Limit:     base.Limits.Limit,
					MaxBytes:  42,
					Retries:   base.Limits.Retries,
					RetryBase: base.Limits.RetryBase,
					RetryMax:  4 * time.Second,
				},
			},
			wantApplied: config.FieldSet{BrowserBin: true, MaxBytes: true, RetryMax: true},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotRuntime, gotApplied := config.MergeFileConfig(base, tt.file, tt.flags)
			if diff := cmp.Diff(tt.wantRuntime, gotRuntime); diff != "" {
				t.Fatalf("MergeFileConfig() runtime mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.wantApplied, gotApplied); diff != "" {
				t.Fatalf("MergeFileConfig() applied fields mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func allMergedFieldsApplied() config.FieldSet {
	return config.FieldSet{
		BrowserBin: true,
		Timeout:    true,
		Limit:      true,
		MaxBytes:   true,
		Retries:    true,
		RetryBase:  true,
		RetryMax:   true,
	}
}
