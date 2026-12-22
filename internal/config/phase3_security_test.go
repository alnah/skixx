package config_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/alnah/skixx/internal/config"
)

func TestLoadFileAcceptsPhase3SecurityConfig(t *testing.T) {
	configJSON := `{
		"browser": {
			"backend": "auto",
			"isolation": "container",
			"mode": "readonly",
			"approval_hosts": ["example.org"],
			"critical_actions": ["download", "input", "connect"],
			"network": {
				"allow_hosts": ["example.org"],
				"allow_ports": [80, 443]
			}
		},
		"audit": {
			"max_bytes": 104857600,
			"retention": "720h"
		}
	}`

	got, err := config.LoadFile(writeConfigFile(t, configJSON))
	if err != nil {
		t.Fatalf("LoadFile(valid Phase 3 security config) error = %v, want nil", err)
	}

	wantBrowser := config.BrowserConfig{
		Backend:         "auto",
		Isolation:       "container",
		Mode:            "readonly",
		ApprovalHosts:   []string{"example.org"},
		CriticalActions: []string{"download", "input", "connect"},
		Network: config.NetworkConfig{
			AllowHosts: []string{"example.org"},
			AllowPorts: []int{80, 443},
		},
	}
	if diff := cmp.Diff(wantBrowser, got.Browser); diff != "" {
		t.Fatalf("LoadFile(browser) mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(config.AuditConfig{MaxBytes: 104857600, Retention: 720 * time.Hour}, got.Audit); diff != "" {
		t.Fatalf("LoadFile(audit) mismatch (-want +got):\n%s", diff)
	}
}

func TestLoadFileAcceptsPhase3SecurityVariants(t *testing.T) {
	tests := []struct {
		name string
		json string
	}{
		{
			name: "podman backend",
			json: `{"browser": {"backend": "podman"}}`,
		},
		{
			name: "docker backend",
			json: `{"browser": {"backend": "docker"}}`,
		},
		{
			name: "host isolation",
			json: `{"browser": {"isolation": "host"}}`,
		},
		{
			name: "interactive mode",
			json: `{"browser": {"mode": "interactive"}}`,
		},
		{
			name: "approval mode",
			json: `{"browser": {"mode": "approval"}}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := config.LoadFile(writeConfigFile(t, tt.json)); err != nil {
				t.Fatalf("LoadFile(%s) error = %v, want nil", tt.name, err)
			}
		})
	}
}

func TestLoadFileRejectsInvalidPhase3Values(t *testing.T) {
	tests := []struct {
		name  string
		json  string
		field string
	}{
		{
			name:  "unknown backend",
			json:  `{"browser": {"backend": "firecracker"}}`,
			field: "browser.backend",
		},
		{
			name:  "unknown isolation",
			json:  `{"browser": {"isolation": "vm"}}`,
			field: "browser.isolation",
		},
		{
			name:  "unknown mode",
			json:  `{"browser": {"mode": "write"}}`,
			field: "browser.mode",
		},
		{
			name:  "approval host with URL",
			json:  `{"browser": {"approval_hosts": ["https://example.org/private"]}}`,
			field: "browser.approval_hosts",
		},
		{
			name:  "approval host empty",
			json:  `{"browser": {"approval_hosts": [""]}}`,
			field: "browser.approval_hosts",
		},
		{
			name:  "unknown critical action",
			json:  `{"browser": {"critical_actions": ["teleport"]}}`,
			field: "browser.critical_actions",
		},
		{
			name:  "network port zero",
			json:  `{"browser": {"network": {"allow_ports": [0]}}}`,
			field: "allow_ports",
		},
		{
			name:  "network port too high",
			json:  `{"browser": {"network": {"allow_ports": [65536]}}}`,
			field: "allow_ports",
		},
		{
			name:  "negative audit max bytes",
			json:  `{"audit": {"max_bytes": -1}}`,
			field: "audit.max_bytes",
		},
		{
			name:  "invalid audit retention",
			json:  `{"audit": {"retention": "forever"}}`,
			field: "audit.retention",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := config.LoadFile(writeConfigFile(t, tt.json))
			if err == nil {
				t.Fatalf("LoadFile(%s) error = nil, want validation error", tt.name)
			}
			if errors.Is(err, config.ErrUnsupportedConfigField) {
				t.Fatalf(
					"LoadFile(%s) error = %v, want validation of known field %q, not unsupported field",
					tt.name,
					err,
					tt.field,
				)
			}
			if !strings.Contains(err.Error(), tt.field) {
				t.Fatalf("LoadFile(%s) error = %v, want it to mention %q", tt.name, err, tt.field)
			}
		})
	}
}

func TestLoadFileAcceptsPhase3NetworkPortBoundaries(t *testing.T) {
	configJSON := `{
		"browser": {
			"network": {
				"allow_hosts": ["example.org"],
				"allow_ports": [1, 80, 443, 65535]
			}
		}
	}`

	if _, err := config.LoadFile(writeConfigFile(t, configJSON)); err != nil {
		t.Fatalf("LoadFile(network port boundaries) error = %v, want nil", err)
	}
}

func TestLoadFileRejectsUnknownAuditField(t *testing.T) {
	_, err := config.LoadFile(writeConfigFile(t, `{"audit": {"unknown_setting": true}}`))
	if !errors.Is(err, config.ErrUnsupportedConfigField) {
		t.Fatalf("LoadFile(unknown audit field) error = %v, want ErrUnsupportedConfigField", err)
	}
	if !strings.Contains(err.Error(), "unknown_setting") {
		t.Fatalf("LoadFile(unknown audit field) error = %v, want it to mention unknown_setting", err)
	}
}

func TestLoadFileRejectsPhase3AllowLoopback(t *testing.T) {
	_, err := config.LoadFile(writeConfigFile(t, `{"browser": {"network": {"allow_loopback": true}}}`))
	if !errors.Is(err, config.ErrUnsupportedConfigField) {
		t.Fatalf("LoadFile(allow_loopback) error = %v, want ErrUnsupportedConfigField", err)
	}
	if !strings.Contains(err.Error(), "allow_loopback") {
		t.Fatalf("LoadFile(allow_loopback) error = %v, want it to mention allow_loopback", err)
	}
}

// Blocker: documented Phase 3 defaults (backend, isolation, mode, network, audit)
// cannot be asserted because FileConfig has no corresponding exported fields yet.
