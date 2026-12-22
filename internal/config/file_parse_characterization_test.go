package config_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/alnah/skixx/internal/config"
	"github.com/alnah/skixx/internal/limits"
)

func TestCharacterizeLoadFilePathsAndDefaults(t *testing.T) {
	t.Run("missing file reports path", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "missing-config.json")
		_, err := config.LoadFile(path)
		if !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("LoadFile() error = %v, want fs.ErrNotExist", err)
		}
		assertCharacterizationErrorContains(t, err, "read config file", path)
	})

	t.Run("empty object yields zero config without defaults", func(t *testing.T) {
		got, err := config.LoadFile(writeConfigFile(t, `{}`))
		if err != nil {
			t.Fatalf("LoadFile() error = %v", err)
		}
		if diff := cmp.Diff(config.FileConfig{}, got); diff != "" {
			t.Fatalf("LoadFile() mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("empty file is rejected", func(t *testing.T) {
		_, err := config.LoadFile(writeConfigFile(t, ``))
		assertCharacterizationErrorContains(t, err, "parse JSON config")
	})

	t.Run("non-object root is rejected", func(t *testing.T) {
		for _, body := range []string{`[]`, `"text"`, `42`, `true`} {
			_, err := config.LoadFile(writeConfigFile(t, body))
			assertCharacterizationErrorContains(t, err, "parse JSON config")
		}
		_, err := config.LoadFile(writeConfigFile(t, `null`))
		assertCharacterizationErrorContains(t, err, "root must be an object")
	})

	t.Run("empty file preserves runtime defaults", func(t *testing.T) {
		base := config.RuntimeConfig{
			BrowserBin: "/usr/bin/fictional-browser",
			Limits:     limits.DefaultOptions(),
		}
		merged, applied := config.MergeFileConfig(base, config.FileConfig{}, config.FieldSet{})
		if diff := cmp.Diff(base, merged); diff != "" {
			t.Fatalf("MergeFileConfig() mismatch (-want +got):\n%s", diff)
		}
		if diff := cmp.Diff(config.FieldSet{}, applied); diff != "" {
			t.Fatalf("MergeFileConfig() applied mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestCharacterizeLoadFileExplicitFieldsAndPresence(t *testing.T) {
	t.Run("full config loads values and presence", func(t *testing.T) {
		got, err := config.LoadFile(writeConfigFile(t, `{
			"browser": {
				"bin": "/opt/fictional/chrome",
				"backend": "podman",
				"isolation": "container",
				"mode": "approval",
				"approval_hosts": ["example.org"],
				"critical_actions": ["download", "input", "connect"],
				"image": "fictional/browser:test",
				"seccomp_profile": "/etc/fictional/seccomp.json",
				"network": {
					"allow_hosts": ["api.example.org"],
					"allow_ports": [443, 8443]
				}
			},
			"limits": {
				"timeout": "30s",
				"limit": 10,
				"max_bytes": 26214400,
				"max_text_bytes": 65536,
				"retries": 2,
				"retry_base": "500ms",
				"retry_max": "5s"
			},
			"audit": {
				"max_bytes": 104857600,
				"retention": "720h"
			}
		}`))
		if err != nil {
			t.Fatalf("LoadFile() error = %v", err)
		}

		want := config.FileConfig{
			Browser: config.BrowserConfig{
				Bin:             "/opt/fictional/chrome",
				Backend:         "podman",
				Isolation:       "container",
				Mode:            "approval",
				ApprovalHosts:   []string{"example.org"},
				CriticalActions: []string{"download", "input", "connect"},
				Image:           "fictional/browser:test",
				SeccompProfile:  "/etc/fictional/seccomp.json",
				Network: config.NetworkConfig{
					AllowHosts: []string{"api.example.org"},
					AllowPorts: []int{443, 8443},
				},
			},
			Limits: limits.Options{
				Timeout:      30 * time.Second,
				Limit:        10,
				MaxBytes:     26_214_400,
				MaxTextBytes: 65_536,
				Retries:      2,
				RetryBase:    500 * time.Millisecond,
				RetryMax:     5 * time.Second,
			},
			Audit: config.AuditConfig{MaxBytes: 104_857_600, Retention: 720 * time.Hour},
			Presence: config.FileConfigPresence{
				BrowserBin:             true,
				BrowserBackend:         true,
				BrowserIsolation:       true,
				BrowserMode:            true,
				BrowserApprovalHosts:   true,
				BrowserCriticalActions: true,
				BrowserImage:           true,
				BrowserSeccompProfile:  true,
				BrowserAllowHosts:      true,
				BrowserAllowPorts:      true,
				Limits: config.LimitsConfigPresence{
					Timeout:      true,
					Limit:        true,
					MaxBytes:     true,
					MaxTextBytes: true,
					Retries:      true,
					RetryBase:    true,
					RetryMax:     true,
				},
			},
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Fatalf("LoadFile() mismatch (-want +got):\n%s", diff)
		}
	})

	browserCases := []struct {
		name string
		body string
		want config.FileConfigPresence
	}{
		{
			name: "bin",
			body: `{"browser": {"bin": "/opt/fictional/chrome"}}`,
			want: config.FileConfigPresence{BrowserBin: true},
		},
		{
			name: "backend",
			body: `{"browser": {"backend": "auto"}}`,
			want: config.FileConfigPresence{BrowserBackend: true},
		},
		{
			name: "isolation",
			body: `{"browser": {"isolation": "host"}}`,
			want: config.FileConfigPresence{BrowserIsolation: true},
		},
		{
			name: "mode",
			body: `{"browser": {"mode": "readonly"}}`,
			want: config.FileConfigPresence{BrowserMode: true},
		},
		{
			name: "approval hosts",
			body: `{"browser": {"approval_hosts": ["example.org"]}}`,
			want: config.FileConfigPresence{BrowserApprovalHosts: true},
		},
		{
			name: "critical actions",
			body: `{"browser": {"critical_actions": ["input"]}}`,
			want: config.FileConfigPresence{BrowserCriticalActions: true},
		},
		{
			name: "image",
			body: `{"browser": {"image": "fictional/browser:test"}}`,
			want: config.FileConfigPresence{BrowserImage: true},
		},
		{
			name: "seccomp profile",
			body: `{"browser": {"seccomp_profile": "/etc/fictional/seccomp.json"}}`,
			want: config.FileConfigPresence{BrowserSeccompProfile: true},
		},
		{
			name: "network allow hosts",
			body: `{"browser": {"network": {"allow_hosts": ["example.org"]}}}`,
			want: config.FileConfigPresence{BrowserAllowHosts: true},
		},
		{
			name: "network allow ports",
			body: `{"browser": {"network": {"allow_ports": [443]}}}`,
			want: config.FileConfigPresence{BrowserAllowPorts: true},
		},
	}

	for _, tt := range browserCases {
		t.Run("browser presence "+tt.name, func(t *testing.T) {
			got, err := config.LoadFile(writeConfigFile(t, tt.body))
			if err != nil {
				t.Fatalf("LoadFile() error = %v", err)
			}
			if diff := cmp.Diff(tt.want, got.Presence); diff != "" {
				t.Fatalf("LoadFile() presence mismatch (-want +got):\n%s", diff)
			}
		})
	}

	limitCases := []struct {
		name string
		body string
		want config.LimitsConfigPresence
	}{
		{name: "timeout", body: `{"limits": {"timeout": "0s"}}`, want: config.LimitsConfigPresence{Timeout: true}},
		{name: "limit", body: `{"limits": {"limit": 0}}`, want: config.LimitsConfigPresence{Limit: true}},
		{name: "max bytes", body: `{"limits": {"max_bytes": 0}}`, want: config.LimitsConfigPresence{MaxBytes: true}},
		{
			name: "max text bytes",
			body: `{"limits": {"max_text_bytes": 1}}`,
			want: config.LimitsConfigPresence{MaxTextBytes: true},
		},
		{name: "retries", body: `{"limits": {"retries": 0}}`, want: config.LimitsConfigPresence{Retries: true}},
		{name: "retry base", body: `{"limits": {"retry_base": "0s"}}`, want: config.LimitsConfigPresence{RetryBase: true}},
		{name: "retry max", body: `{"limits": {"retry_max": "0s"}}`, want: config.LimitsConfigPresence{RetryMax: true}},
	}

	for _, tt := range limitCases {
		t.Run("limit presence "+tt.name, func(t *testing.T) {
			got, err := config.LoadFile(writeConfigFile(t, tt.body))
			if err != nil {
				t.Fatalf("LoadFile() error = %v", err)
			}
			if diff := cmp.Diff(config.FileConfigPresence{Limits: tt.want}, got.Presence); diff != "" {
				t.Fatalf("LoadFile() presence mismatch (-want +got):\n%s", diff)
			}
		})
	}

	t.Run("empty arrays keep presence flags", func(t *testing.T) {
		got, err := config.LoadFile(writeConfigFile(t, `{
			"browser": {
				"approval_hosts": [],
				"critical_actions": [],
				"network": {"allow_hosts": [], "allow_ports": []}
			}
		}`))
		if err != nil {
			t.Fatalf("LoadFile() error = %v", err)
		}
		want := config.FileConfigPresence{
			BrowserApprovalHosts:   true,
			BrowserCriticalActions: true,
			BrowserAllowHosts:      true,
			BrowserAllowPorts:      true,
		}
		if diff := cmp.Diff(want, got.Presence); diff != "" {
			t.Fatalf("LoadFile() presence mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("audit does not set presence", func(t *testing.T) {
		got, err := config.LoadFile(writeConfigFile(t, `{"audit": {"max_bytes": 0, "retention": "0s"}}`))
		if err != nil {
			t.Fatalf("LoadFile() error = %v", err)
		}
		if diff := cmp.Diff(config.FileConfig{}, got); diff != "" {
			t.Fatalf("LoadFile() mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestCharacterizeLoadFileLimitsBoundaries(t *testing.T) {
	accepted := []struct {
		name string
		body string
		want limits.Options
	}{
		{
			name: "zero values",
			body: `{"limits": {"timeout": "0s", "limit": 0, "max_bytes": 0, ` +
				`"retries": 0, "retry_base": "0s", "retry_max": "0s"}}`,
			want: limits.Options{},
		},
		{
			name: "positive values and fractional duration",
			body: `{
				"limits": {
					"timeout": "1.5s",
					"limit": 20,
					"max_bytes": 9223372036854775807,
					"max_text_bytes": 64,
					"retries": 3,
					"retry_base": "250ms",
					"retry_max": "2s"
				}
			}`,
			want: limits.Options{
				Timeout:      1500 * time.Millisecond,
				Limit:        20,
				MaxBytes:     9_223_372_036_854_775_807,
				MaxTextBytes: 64,
				Retries:      3,
				RetryBase:    250 * time.Millisecond,
				RetryMax:     2 * time.Second,
			},
		},
		{
			name: "minimal max text bytes",
			body: `{"limits": {"max_text_bytes": 1}}`,
			want: limits.Options{MaxTextBytes: 1},
		},
	}

	for _, tt := range accepted {
		t.Run("accepts "+tt.name, func(t *testing.T) {
			got, err := config.LoadFile(writeConfigFile(t, tt.body))
			if err != nil {
				t.Fatalf("LoadFile() error = %v", err)
			}
			if diff := cmp.Diff(tt.want, got.Limits); diff != "" {
				t.Fatalf("LoadFile() limits mismatch (-want +got):\n%s", diff)
			}
		})
	}

	rejected := []struct {
		name string
		body string
		want []string
	}{
		{
			name: "negative timeout",
			body: `{"limits": {"timeout": "-1ns"}}`,
			want: []string{"limits.timeout", "non-negative"},
		},
		{
			name: "invalid timeout text",
			body: `{"limits": {"timeout": "soon"}}`,
			want: []string{"limits.timeout"},
		},
		{
			name: "numeric timeout",
			body: `{"limits": {"timeout": 7}}`,
			want: []string{"limits.timeout", "duration must be a string"},
		},
		{
			name: "boolean retry base",
			body: `{"limits": {"retry_base": true}}`,
			want: []string{"limits.retry_base", "duration must be a string"},
		},
		{
			name: "negative retry max",
			body: `{"limits": {"retry_max": "-500ms"}}`,
			want: []string{"limits.retry_max", "non-negative"},
		},
		{
			name: "negative limit",
			body: `{"limits": {"limit": -1}}`,
			want: []string{"limits.limit", "non-negative"},
		},
		{
			name: "string limit",
			body: `{"limits": {"limit": "10"}}`,
			want: []string{"limits.limit"},
		},
		{
			name: "fractional limit",
			body: `{"limits": {"limit": 1.5}}`,
			want: []string{"limits.limit"},
		},
		{
			name: "negative max bytes",
			body: `{"limits": {"max_bytes": -1}}`,
			want: []string{"limits.max_bytes", "non-negative"},
		},
		{
			name: "overflow max bytes",
			body: `{"limits": {"max_bytes": 9223372036854775808}}`,
			want: []string{"limits.max_bytes"},
		},
		{
			name: "boolean max bytes",
			body: `{"limits": {"max_bytes": true}}`,
			want: []string{"limits.max_bytes"},
		},
		{
			name: "zero max text bytes",
			body: `{"limits": {"max_text_bytes": 0}}`,
			want: []string{"limits.max_text_bytes", "must be greater than 0"},
		},
		{
			name: "negative max text bytes",
			body: `{"limits": {"max_text_bytes": -1}}`,
			want: []string{"limits.max_text_bytes", "must be greater than 0"},
		},
		{
			name: "array max text bytes",
			body: `{"limits": {"max_text_bytes": [1]}}`,
			want: []string{"limits.max_text_bytes"},
		},
		{
			name: "negative retries",
			body: `{"limits": {"retries": -1}}`,
			want: []string{"limits.retries", "non-negative"},
		},
		{
			name: "object retries",
			body: `{"limits": {"retries": {"count": 1}}}`,
			want: []string{"limits.retries"},
		},
		{
			name: "limits null",
			body: `{"limits": null}`,
			want: []string{"limits", "must be an object"},
		},
		{
			name: "limits array",
			body: `{"limits": []}`,
			want: []string{"parse JSON config limits"},
		},
	}

	for _, tt := range rejected {
		t.Run("rejects "+tt.name, func(t *testing.T) {
			_, err := config.LoadFile(writeConfigFile(t, tt.body))
			if err == nil {
				t.Fatal("LoadFile() error = nil, want validation error")
			}
			assertCharacterizationErrorContains(t, err, tt.want...)
		})
	}
}

func TestCharacterizeLoadFileBrowserAndNetwork(t *testing.T) {
	accepted := []string{
		`{"browser": {"backend": "auto"}}`,
		`{"browser": {"backend": "podman"}}`,
		`{"browser": {"backend": "docker"}}`,
		`{"browser": {"isolation": "container"}}`,
		`{"browser": {"isolation": "host"}}`,
		`{"browser": {"mode": "readonly"}}`,
		`{"browser": {"mode": "interactive"}}`,
		`{"browser": {"mode": "approval"}}`,
		`{"browser": {"approval_hosts": ["example.org", "api.example.org"]}}`,
		`{"browser": {"critical_actions": ["download", "input", "connect"]}}`,
		`{"browser": {"image": "fictional/browser:test"}}`,
		`{"browser": {"seccomp_profile": "/etc/fictional/seccomp.json"}}`,
		`{"browser": {"network": {}}}`,
		`{"browser": {"network": {"allow_hosts": ["example.org"], "allow_ports": [1, 443, 65535]}}}`,
	}

	for _, body := range accepted {
		t.Run("accepts "+body, func(t *testing.T) {
			if _, err := config.LoadFile(writeConfigFile(t, body)); err != nil {
				t.Fatalf("LoadFile() error = %v", err)
			}
		})
	}

	rejected := []struct {
		name string
		body string
		want []string
	}{
		{name: "unknown backend", body: `{"browser": {"backend": "firecracker"}}`, want: []string{"browser.backend"}},
		{name: "numeric backend", body: `{"browser": {"backend": 1}}`, want: []string{"browser.backend"}},
		{name: "unknown isolation", body: `{"browser": {"isolation": "vm"}}`, want: []string{"browser.isolation"}},
		{name: "unknown mode", body: `{"browser": {"mode": "write"}}`, want: []string{"browser.mode"}},
		{name: "empty bin", body: `{"browser": {"bin": ""}}`, want: []string{"browser.bin", "must not be empty"}},
		{name: "null bin", body: `{"browser": {"bin": null}}`, want: []string{"browser.bin", "must not be empty"}},
		{name: "empty image", body: `{"browser": {"image": ""}}`, want: []string{"browser.image"}},
		{name: "whitespace image", body: `{"browser": {"image": "  "}}`, want: []string{"browser.image"}},
		{name: "numeric image", body: `{"browser": {"image": 7}}`, want: []string{"browser.image"}},
		{
			name: "empty seccomp profile",
			body: `{"browser": {"seccomp_profile": ""}}`,
			want: []string{"browser.seccomp_profile"},
		},
		{
			name: "whitespace seccomp profile",
			body: `{"browser": {"seccomp_profile": "\t"}}`,
			want: []string{"browser.seccomp_profile"},
		},
		{
			name: "approval host scheme",
			body: `{"browser": {"approval_hosts": ["https://example.org"]}}`,
			want: []string{"browser.approval_hosts"},
		},
		{
			name: "approval host path",
			body: `{"browser": {"approval_hosts": ["example.org/private"]}}`,
			want: []string{"browser.approval_hosts"},
		},
		{
			name: "approval host port",
			body: `{"browser": {"approval_hosts": ["example.org:443"]}}`,
			want: []string{"browser.approval_hosts"},
		},
		{
			name: "approval host userinfo",
			body: `{"browser": {"approval_hosts": ["user@example.org"]}}`,
			want: []string{"browser.approval_hosts"},
		},
		{
			name: "approval host whitespace",
			body: `{"browser": {"approval_hosts": ["example .org"]}}`,
			want: []string{"browser.approval_hosts"},
		},
		{
			name: "approval host empty",
			body: `{"browser": {"approval_hosts": [""]}}`,
			want: []string{"browser.approval_hosts"},
		},
		{
			name: "approval hosts non-array",
			body: `{"browser": {"approval_hosts": "example.org"}}`,
			want: []string{"browser.approval_hosts"},
		},
		{
			name: "approval hosts numeric item",
			body: `{"browser": {"approval_hosts": [7]}}`,
			want: []string{"browser.approval_hosts"},
		},
		{
			name: "unknown critical action",
			body: `{"browser": {"critical_actions": ["teleport"]}}`,
			want: []string{"browser.critical_actions"},
		},
		{
			name: "critical actions non-array",
			body: `{"browser": {"critical_actions": "input"}}`,
			want: []string{"browser.critical_actions"},
		},
		{
			name: "network host scheme",
			body: `{"browser": {"network": {"allow_hosts": ["http://example.org"]}}}`,
			want: []string{"browser.network.allow_hosts"},
		},
		{
			name: "network host empty",
			body: `{"browser": {"network": {"allow_hosts": [""]}}}`,
			want: []string{"browser.network.allow_hosts"},
		},
		{
			name: "network port zero",
			body: `{"browser": {"network": {"allow_ports": [0]}}}`,
			want: []string{"browser.network.allow_ports", "between 1 and 65535"},
		},
		{
			name: "network port negative",
			body: `{"browser": {"network": {"allow_ports": [-1]}}}`,
			want: []string{"browser.network.allow_ports", "between 1 and 65535"},
		},
		{
			name: "network port too high",
			body: `{"browser": {"network": {"allow_ports": [65536]}}}`,
			want: []string{"browser.network.allow_ports", "between 1 and 65535"},
		},
		{
			name: "network port fractional",
			body: `{"browser": {"network": {"allow_ports": [443.5]}}}`,
			want: []string{"browser.network.allow_ports"},
		},
		{
			name: "network null",
			body: `{"browser": {"network": null}}`,
			want: []string{"browser.network", "must be an object"},
		},
		{
			name: "network array",
			body: `{"browser": {"network": []}}`,
			want: []string{"parse JSON config browser.network"},
		},
		{
			name: "browser array",
			body: `{"browser": []}`,
			want: []string{"parse JSON config browser"},
		},
	}

	for _, tt := range rejected {
		t.Run("rejects "+tt.name, func(t *testing.T) {
			_, err := config.LoadFile(writeConfigFile(t, tt.body))
			if err == nil {
				t.Fatal("LoadFile() error = nil, want validation error")
			}
			if errors.Is(err, config.ErrUnsupportedConfigField) {
				t.Fatalf("LoadFile() error = %v, want validation error for known field", err)
			}
			assertCharacterizationErrorContains(t, err, tt.want...)
		})
	}
}

func TestCharacterizeLoadFileAudit(t *testing.T) {
	t.Run("accepts zero and positive values", func(t *testing.T) {
		tests := []struct {
			name string
			body string
			want config.AuditConfig
		}{
			{name: "zero values", body: `{"audit": {"max_bytes": 0, "retention": "0s"}}`, want: config.AuditConfig{}},
			{
				name: "positive values",
				body: `{"audit": {"max_bytes": 104857600, "retention": "720h"}}`,
				want: config.AuditConfig{MaxBytes: 104_857_600, Retention: 720 * time.Hour},
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				got, err := config.LoadFile(writeConfigFile(t, tt.body))
				if err != nil {
					t.Fatalf("LoadFile() error = %v", err)
				}
				if diff := cmp.Diff(tt.want, got.Audit); diff != "" {
					t.Fatalf("LoadFile() audit mismatch (-want +got):\n%s", diff)
				}
			})
		}
	})

	rejected := []struct {
		name string
		body string
		want []string
	}{
		{name: "null audit", body: `{"audit": null}`, want: []string{"audit", "must be an object"}},
		{name: "array audit", body: `{"audit": []}`, want: []string{"parse JSON config audit"}},
		{name: "negative max bytes", body: `{"audit": {"max_bytes": -1}}`, want: []string{"audit.max_bytes", "non-negative"}},
		{name: "string max bytes", body: `{"audit": {"max_bytes": "big"}}`, want: []string{"audit.max_bytes"}},
		{name: "fractional max bytes", body: `{"audit": {"max_bytes": 1.5}}`, want: []string{"audit.max_bytes"}},
		{name: "invalid retention", body: `{"audit": {"retention": "forever"}}`, want: []string{"audit.retention"}},
		{
			name: "numeric retention",
			body: `{"audit": {"retention": 60}}`,
			want: []string{"audit.retention", "duration must be a string"},
		},
		{
			name: "negative retention",
			body: `{"audit": {"retention": "-1h"}}`,
			want: []string{"audit.retention", "non-negative"},
		},
	}

	for _, tt := range rejected {
		t.Run("rejects "+tt.name, func(t *testing.T) {
			_, err := config.LoadFile(writeConfigFile(t, tt.body))
			if err == nil {
				t.Fatal("LoadFile() error = nil, want validation error")
			}
			if errors.Is(err, config.ErrUnsupportedConfigField) {
				t.Fatalf("LoadFile() error = %v, want validation error for known field", err)
			}
			assertCharacterizationErrorContains(t, err, tt.want...)
		})
	}
}

func TestCharacterizeLoadFileRejectsUnknownKeys(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		wantField string
		omit      string
	}{
		{name: "top level", body: `{"unknown": true}`, wantField: "unknown"},
		{name: "top level proxy", body: `{"proxy": "http://fictional.invalid"}`, wantField: "proxy"},
		{name: "browser field", body: `{"browser": {"path": "/tmp/fictional"}}`, wantField: "browser.path"},
		{
			name:      "browser field hides value",
			body:      `{"browser": {"unknown_setting": "fictional-secret-value"}}`,
			wantField: "browser.unknown_setting",
			omit:      "fictional-secret-value",
		},
		{name: "limits field", body: `{"limits": {"count": 10}}`, wantField: "limits.count"},
		{name: "audit field", body: `{"audit": {"unknown_setting": true}}`, wantField: "audit.unknown_setting"},
		{
			name:      "network field",
			body:      `{"browser": {"network": {"allow_loopback": true}}}`,
			wantField: "browser.network.allow_loopback",
		},
		{
			name:      "network proxy field",
			body:      `{"browser": {"network": {"proxy": "http://fictional.invalid"}}}`,
			wantField: "browser.network.proxy",
		},
	}

	for _, tt := range tests {
		t.Run("rejects "+tt.name, func(t *testing.T) {
			_, err := config.LoadFile(writeConfigFile(t, tt.body))
			if !errors.Is(err, config.ErrUnsupportedConfigField) {
				t.Fatalf("LoadFile() error = %v, want ErrUnsupportedConfigField", err)
			}
			assertCharacterizationErrorContains(t, err, "unsupported config field", tt.wantField)
			if tt.omit != "" && strings.Contains(err.Error(), tt.omit) {
				t.Fatalf("LoadFile() error = %v, want it to omit %q", err, tt.omit)
			}
		})
	}
}

func TestCharacterizeLoadFileJSONSerialization(t *testing.T) {
	t.Run("zero config", func(t *testing.T) {
		loaded, err := config.LoadFile(writeConfigFile(t, `{}`))
		if err != nil {
			t.Fatalf("LoadFile() error = %v", err)
		}
		encoded, err := json.Marshal(loaded)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		want := `{"browser":{"bin":"","network":{}},` +
			`"limits":{"Timeout":0,"Limit":0,"MaxBytes":0,"MaxTextBytes":0,` +
			`"Retries":0,"RetryBase":0,"RetryMax":0},"audit":{}}`
		if string(encoded) != want {
			t.Fatalf("json.Marshal() = %s, want %s", encoded, want)
		}
	})

	t.Run("full config omits presence and audit retention", func(t *testing.T) {
		loaded, err := config.LoadFile(writeConfigFile(t, `{
			"browser": {
				"bin": "/opt/fictional/chrome",
				"backend": "podman",
				"isolation": "container",
				"mode": "approval",
				"approval_hosts": ["example.org"],
				"critical_actions": ["download", "input"],
				"image": "fictional/browser:test",
				"seccomp_profile": "/etc/fictional/seccomp.json",
				"network": {"allow_hosts": ["api.example.org"], "allow_ports": [443, 8443]}
			},
			"limits": {
				"timeout": "30s",
				"limit": 10,
				"max_bytes": 26214400,
				"max_text_bytes": 65536,
				"retries": 2,
				"retry_base": "500ms",
				"retry_max": "5s"
			},
			"audit": {"max_bytes": 104857600, "retention": "720h"}
		}`))
		if err != nil {
			t.Fatalf("LoadFile() error = %v", err)
		}
		encoded, err := json.Marshal(loaded)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		want := `{"browser":{"bin":"/opt/fictional/chrome","backend":"podman",` +
			`"isolation":"container","mode":"approval","approval_hosts":["example.org"],` +
			`"critical_actions":["download","input"],"image":"fictional/browser:test",` +
			`"seccomp_profile":"/etc/fictional/seccomp.json",` +
			`"network":{"allow_hosts":["api.example.org"],"allow_ports":[443,8443]}},` +
			`"limits":{"Timeout":30000000000,"Limit":10,"MaxBytes":26214400,` +
			`"MaxTextBytes":65536,"Retries":2,"RetryBase":500000000,` +
			`"RetryMax":5000000000},"audit":{"max_bytes":104857600}}`
		if string(encoded) != want {
			t.Fatalf("json.Marshal() = %s, want %s", encoded, want)
		}
		if strings.Contains(string(encoded), "Presence") || strings.Contains(string(encoded), "Retention") {
			t.Fatalf("json.Marshal() = %s, want Presence and Retention omitted", encoded)
		}
	})
}

func TestCharacterizeMergeFileConfigExplicitFlags(t *testing.T) {
	loaded, err := config.LoadFile(writeConfigFile(t, `{
		"browser": {
			"bin": "/opt/fictional/chrome",
			"backend": "podman",
			"isolation": "container",
			"mode": "approval",
			"approval_hosts": ["example.org"],
			"critical_actions": ["download", "input"],
			"image": "fictional/browser:test",
			"seccomp_profile": "/etc/fictional/seccomp.json",
			"network": {"allow_hosts": ["api.example.org"], "allow_ports": [443, 8443]}
		},
		"limits": {
			"timeout": "45s",
			"limit": 12,
			"max_bytes": 1048576,
			"max_text_bytes": 32768,
			"retries": 4,
			"retry_base": "750ms",
			"retry_max": "9s"
		}
	}`))
	if err != nil {
		t.Fatalf("LoadFile() error = %v", err)
	}

	base := config.RuntimeConfig{
		BrowserBin:             "/usr/bin/base-browser",
		BrowserBackend:         "auto",
		BrowserIsolation:       "host",
		BrowserMode:            "readonly",
		BrowserApprovalHosts:   []string{"base.example.org"},
		BrowserCriticalActions: []string{"connect"},
		BrowserImage:           "base/browser:test",
		BrowserSeccompProfile:  "/etc/base/seccomp.json",
		BrowserAllowHosts:      []string{"base.example.org"},
		BrowserAllowPorts:      []int{80},
		Limits:                 limits.DefaultOptions(),
	}
	allFlags := config.FieldSet{
		BrowserBin:             true,
		BrowserBackend:         true,
		BrowserIsolation:       true,
		BrowserMode:            true,
		BrowserApprovalHosts:   true,
		BrowserCriticalActions: true,
		BrowserImage:           true,
		BrowserSeccompProfile:  true,
		BrowserAllowHosts:      true,
		BrowserAllowPorts:      true,
		Timeout:                true,
		Limit:                  true,
		MaxBytes:               true,
		MaxTextBytes:           true,
		Retries:                true,
		RetryBase:              true,
		RetryMax:               true,
	}

	t.Run("explicit flags preserve base values", func(t *testing.T) {
		merged, applied := config.MergeFileConfig(base, loaded, allFlags)
		if diff := cmp.Diff(base, merged); diff != "" {
			t.Fatalf("MergeFileConfig() mismatch (-want +got):\n%s", diff)
		}
		if diff := cmp.Diff(config.FieldSet{}, applied); diff != "" {
			t.Fatalf("MergeFileConfig() applied mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("absent flags apply every file field", func(t *testing.T) {
		merged, applied := config.MergeFileConfig(base, loaded, config.FieldSet{})
		want := config.RuntimeConfig{
			BrowserBin:             loaded.Browser.Bin,
			BrowserBackend:         loaded.Browser.Backend,
			BrowserIsolation:       loaded.Browser.Isolation,
			BrowserMode:            loaded.Browser.Mode,
			BrowserApprovalHosts:   loaded.Browser.ApprovalHosts,
			BrowserCriticalActions: loaded.Browser.CriticalActions,
			BrowserImage:           loaded.Browser.Image,
			BrowserSeccompProfile:  loaded.Browser.SeccompProfile,
			BrowserAllowHosts:      loaded.Browser.Network.AllowHosts,
			BrowserAllowPorts:      loaded.Browser.Network.AllowPorts,
			Limits:                 loaded.Limits,
		}
		if diff := cmp.Diff(want, merged); diff != "" {
			t.Fatalf("MergeFileConfig() mismatch (-want +got):\n%s", diff)
		}
		if diff := cmp.Diff(allFlags, applied); diff != "" {
			t.Fatalf("MergeFileConfig() applied mismatch (-want +got):\n%s", diff)
		}
	})
}

func assertCharacterizationErrorContains(t *testing.T, err error, parts ...string) {
	t.Helper()

	if err == nil {
		t.Fatalf("error = nil, want error containing %q", parts)
	}
	for _, part := range parts {
		if !strings.Contains(err.Error(), part) {
			t.Fatalf("error = %v, want it to contain %q", err, part)
		}
	}
}
