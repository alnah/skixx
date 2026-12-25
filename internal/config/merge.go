package config

import "github.com/alnah/skixx/internal/limits"

// RuntimeConfig contains merged non-secret settings for one CLI execution.
type RuntimeConfig struct {
	BrowserBin             string
	BrowserEngine          string
	BrowserBackend         string
	BrowserIsolation       string
	BrowserMode            string
	BrowserApprovalHosts   []string
	BrowserCriticalActions []string
	BrowserImage           string
	BrowserSeccompProfile  string
	BrowserAllowHosts      []string
	BrowserAllowPorts      []int
	Limits                 limits.Options
}

// FieldSet selects non-secret config fields for precedence decisions.
type FieldSet struct {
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
	Timeout                bool
	Limit                  bool
	MaxBytes               bool
	MaxTextBytes           bool
	Retries                bool
	RetryBase              bool
	RetryMax               bool
}

// MergeFileConfig applies file values unless command flags already set them.
//
//nolint:gocyclo // Field precedence remains explicit per field.
func MergeFileConfig(base RuntimeConfig, file FileConfig, flags FieldSet) (RuntimeConfig, FieldSet) {
	merged := base
	applied := FieldSet{}

	if file.Presence.BrowserBin && !flags.BrowserBin {
		merged.BrowserBin = file.Browser.Bin
		applied.BrowserBin = true
	}
	if file.Presence.BrowserEngine && !flags.BrowserEngine {
		merged.BrowserEngine = file.Browser.Engine
		applied.BrowserEngine = true
	}
	if file.Presence.BrowserBackend && !flags.BrowserBackend {
		merged.BrowserBackend = file.Browser.Backend
		applied.BrowserBackend = true
	}
	if file.Presence.BrowserIsolation && !flags.BrowserIsolation {
		merged.BrowserIsolation = file.Browser.Isolation
		applied.BrowserIsolation = true
	}
	if file.Presence.BrowserMode && !flags.BrowserMode {
		merged.BrowserMode = file.Browser.Mode
		applied.BrowserMode = true
	}
	if file.Presence.BrowserApprovalHosts && !flags.BrowserApprovalHosts {
		merged.BrowserApprovalHosts = append([]string(nil), file.Browser.ApprovalHosts...)
		applied.BrowserApprovalHosts = true
	}
	if file.Presence.BrowserCriticalActions && !flags.BrowserCriticalActions {
		merged.BrowserCriticalActions = append([]string(nil), file.Browser.CriticalActions...)
		applied.BrowserCriticalActions = true
	}
	if file.Presence.BrowserAllowHosts && !flags.BrowserAllowHosts {
		merged.BrowserAllowHosts = append([]string(nil), file.Browser.Network.AllowHosts...)
		applied.BrowserAllowHosts = true
	}
	if file.Presence.BrowserAllowPorts && !flags.BrowserAllowPorts {
		merged.BrowserAllowPorts = append([]int(nil), file.Browser.Network.AllowPorts...)
		applied.BrowserAllowPorts = true
	}
	if file.Presence.BrowserImage && !flags.BrowserImage {
		merged.BrowserImage = file.Browser.Image
		applied.BrowserImage = true
	}
	if file.Presence.BrowserSeccompProfile && !flags.BrowserSeccompProfile {
		merged.BrowserSeccompProfile = file.Browser.SeccompProfile
		applied.BrowserSeccompProfile = true
	}
	mergeLimitsConfig(&merged.Limits, file.Limits, file.Presence.Limits, flags, &applied)

	return merged, applied
}

func mergeLimitsConfig(
	base *limits.Options,
	file limits.Options,
	filePresence LimitsConfigPresence,
	flags FieldSet,
	applied *FieldSet,
) {
	if filePresence.Timeout && !flags.Timeout {
		base.Timeout = file.Timeout
		applied.Timeout = true
	}
	if filePresence.Limit && !flags.Limit {
		base.Limit = file.Limit
		applied.Limit = true
	}
	if filePresence.MaxBytes && !flags.MaxBytes {
		base.MaxBytes = file.MaxBytes
		applied.MaxBytes = true
	}
	if filePresence.MaxTextBytes && !flags.MaxTextBytes {
		base.MaxTextBytes = file.MaxTextBytes
		applied.MaxTextBytes = true
	}
	if filePresence.Retries && !flags.Retries {
		base.Retries = file.Retries
		applied.Retries = true
	}
	if filePresence.RetryBase && !flags.RetryBase {
		base.RetryBase = file.RetryBase
		applied.RetryBase = true
	}
	if filePresence.RetryMax && !flags.RetryMax {
		base.RetryMax = file.RetryMax
		applied.RetryMax = true
	}
}
