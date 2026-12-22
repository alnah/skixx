package config_test

import (
	"testing"

	"github.com/alnah/skixx/internal/config"
)

//nolint:gocyclo // Test keeps load, presence and merge assertions explicit.
func TestLoadFilePhase3ContainerFieldsAndMerge(t *testing.T) {
	got, err := config.LoadFile(writeConfigFile(t, `{
		"browser": {
			"backend": "podman",
			"isolation": "container",
			"mode": "approval",
			"approval_hosts": ["example.org"],
			"critical_actions": ["input", "download"],
			"network": {"allow_hosts": ["api.example.org"], "allow_ports": [443, 8443]},
			"image": "skixx/browser:test",
			"seccomp_profile": "/etc/skixx/seccomp.json"
		}
	}`))
	if err != nil {
		t.Fatalf("LoadFile() error = %v", err)
	}
	if got.Browser.Backend != "podman" || got.Browser.Isolation != "container" ||
		got.Browser.Mode != "approval" || len(got.Browser.ApprovalHosts) != 1 ||
		len(got.Browser.CriticalActions) != 2 || got.Browser.Image != "skixx/browser:test" ||
		got.Browser.SeccompProfile != "/etc/skixx/seccomp.json" {
		t.Fatalf("LoadFile() browser = %#v", got.Browser)
	}
	if got.Browser.Network.AllowHosts[0] != "api.example.org" || got.Browser.Network.AllowPorts[1] != 8443 {
		t.Fatalf("LoadFile() network = %#v", got.Browser.Network)
	}
	if !got.Presence.BrowserBackend || !got.Presence.BrowserIsolation || !got.Presence.BrowserMode ||
		!got.Presence.BrowserApprovalHosts || !got.Presence.BrowserCriticalActions ||
		!got.Presence.BrowserAllowHosts || !got.Presence.BrowserAllowPorts ||
		!got.Presence.BrowserImage || !got.Presence.BrowserSeccompProfile {
		t.Fatalf("LoadFile() presence = %#v", got.Presence)
	}

	base := config.RuntimeConfig{
		BrowserBin:             "/base/chrome",
		BrowserBackend:         "auto",
		BrowserIsolation:       "host",
		BrowserMode:            "readonly",
		BrowserApprovalHosts:   []string{"base.test"},
		BrowserCriticalActions: []string{"connect"},
		BrowserImage:           "base/image",
		BrowserSeccompProfile:  "/base/seccomp.json",
	}
	merged, applied := config.MergeFileConfig(base, got, config.FieldSet{})
	if merged.BrowserBackend != "podman" || merged.BrowserIsolation != "container" ||
		merged.BrowserMode != "approval" || len(merged.BrowserApprovalHosts) != 1 ||
		len(merged.BrowserCriticalActions) != 2 || len(merged.BrowserAllowHosts) != 1 ||
		len(merged.BrowserAllowPorts) != 2 || merged.BrowserImage != "skixx/browser:test" ||
		merged.BrowserSeccompProfile != "/etc/skixx/seccomp.json" {
		t.Fatalf("MergeFileConfig() = %#v", merged)
	}
	if !applied.BrowserBackend || !applied.BrowserIsolation || !applied.BrowserMode ||
		!applied.BrowserApprovalHosts || !applied.BrowserCriticalActions ||
		!applied.BrowserAllowHosts || !applied.BrowserAllowPorts ||
		!applied.BrowserImage || !applied.BrowserSeccompProfile {
		t.Fatalf("MergeFileConfig() applied = %#v", applied)
	}
}
