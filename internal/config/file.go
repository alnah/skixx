package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/alnah/skixx/internal/limits"
)

// ErrUnsupportedConfigField reports a config field outside the file schema.
var ErrUnsupportedConfigField = errors.New("unsupported config field")

// FileConfig contains non-secret settings loaded from an explicit JSON config file.
type FileConfig struct {
	Browser  BrowserConfig      `json:"browser"`
	Limits   limits.Options     `json:"limits"`
	Audit    AuditConfig        `json:"audit"`
	Presence FileConfigPresence `json:"-"`
}

// BrowserConfig contains browser settings from the config file.
type BrowserConfig struct {
	Bin             string        `json:"bin"`
	Engine          string        `json:"engine,omitempty"`
	Backend         string        `json:"backend,omitempty"`
	Isolation       string        `json:"isolation,omitempty"`
	Mode            string        `json:"mode,omitempty"`
	ApprovalHosts   []string      `json:"approval_hosts,omitempty"`
	CriticalActions []string      `json:"critical_actions,omitempty"`
	Image           string        `json:"image,omitempty"`
	SeccompProfile  string        `json:"seccomp_profile,omitempty"`
	Network         NetworkConfig `json:"network"`
}

// FileConfigPresence reports fields explicitly present in the config file.
type FileConfigPresence struct {
	BrowserBin             bool
	BrowserEngine          bool
	BrowserBackend         bool
	BrowserIsolation       bool
	BrowserMode            bool
	BrowserApprovalHosts   bool
	BrowserCriticalActions bool
	BrowserImage           bool
	BrowserSeccompProfile  bool
	BrowserAllowHosts      bool
	BrowserAllowPorts      bool
	Limits                 LimitsConfigPresence
}

// LimitsConfigPresence reports limit fields explicitly present in the config file.
type LimitsConfigPresence struct {
	Timeout      bool
	Limit        bool
	MaxBytes     bool
	MaxTextBytes bool
	Retries      bool
	RetryBase    bool
	RetryMax     bool
}

// LoadFile loads non-secret settings from an explicit JSON config file path.
func LoadFile(path string) (FileConfig, error) {
	data, err := os.ReadFile(path) //nolint:gosec // Config path is an explicit user argument.
	if err != nil {
		return FileConfig{}, fmt.Errorf("read config file %q: %w", path, err)
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return FileConfig{}, fmt.Errorf("parse JSON config: %w", err)
	}
	if raw == nil {
		return FileConfig{}, fmt.Errorf("parse JSON config: root must be an object")
	}

	topLevelFields := map[string]struct{}{"browser": {}, "limits": {}, "audit": {}}
	if err := rejectUnsupportedConfigFields(raw, topLevelFields, ""); err != nil {
		return FileConfig{}, err
	}

	var fileConfig FileConfig
	if data, ok := raw["browser"]; ok {
		browser, present, err := parseFileBrowserOptions(data)
		if err != nil {
			return FileConfig{}, err
		}
		fileConfig.Browser = browser
		fileConfig.Presence.BrowserBin = present.BrowserBin
		fileConfig.Presence.BrowserEngine = present.BrowserEngine
		fileConfig.Presence.BrowserBackend = present.BrowserBackend
		fileConfig.Presence.BrowserIsolation = present.BrowserIsolation
		fileConfig.Presence.BrowserImage = present.BrowserImage
		fileConfig.Presence.BrowserSeccompProfile = present.BrowserSeccompProfile
		fileConfig.Presence.BrowserMode = present.BrowserMode
		fileConfig.Presence.BrowserApprovalHosts = present.BrowserApprovalHosts
		fileConfig.Presence.BrowserCriticalActions = present.BrowserCriticalActions
		fileConfig.Presence.BrowserAllowHosts = present.BrowserAllowHosts
		fileConfig.Presence.BrowserAllowPorts = present.BrowserAllowPorts
	}
	if data, ok := raw["limits"]; ok {
		limitOptions, present, err := parseFileLimits(data)
		if err != nil {
			return FileConfig{}, err
		}
		fileConfig.Limits = limitOptions
		fileConfig.Presence.Limits = present
	}
	if data, ok := raw["audit"]; ok {
		auditConfig, err := parseFileAuditOptions(data)
		if err != nil {
			return FileConfig{}, err
		}
		fileConfig.Audit = auditConfig
	}

	return fileConfig, nil
}
