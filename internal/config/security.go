package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrUnknownBrowserEngine reports a browser.engine value outside the supported set.
var ErrUnknownBrowserEngine = errors.New("unsupported browser engine")

// NetworkConfig contains destination allowlists for browser egress.
type NetworkConfig struct {
	AllowHosts []string `json:"allow_hosts,omitempty"`
	AllowPorts []int    `json:"allow_ports,omitempty"`
}

// AuditConfig contains non-secret audit retention settings.
type AuditConfig struct {
	MaxBytes  int64         `json:"max_bytes,omitempty"`
	Retention time.Duration `json:"-"`
}

var (
	browserEngines = map[string]struct{}{
		"moli":    {},
		"obscura": {},
		"chrome":  {},
	}
	browserBackends = map[string]struct{}{
		"auto":   {},
		"podman": {},
		"docker": {},
	}
	browserIsolations = map[string]struct{}{
		"container": {},
		"host":      {},
	}
	browserModes = map[string]struct{}{
		"readonly":    {},
		"interactive": {},
		"approval":    {},
	}
	criticalActions = map[string]struct{}{
		"download": {},
		"input":    {},
		"connect":  {},
	}
)

func parseBrowserSecurityOptions(raw map[string]json.RawMessage, browser *BrowserConfig) error {
	if data, ok := raw["backend"]; ok {
		value, err := parseEnumValue(data, "browser.backend", browserBackends)
		if err != nil {
			return err
		}
		browser.Backend = value
	}
	if data, ok := raw["isolation"]; ok {
		value, err := parseEnumValue(data, "browser.isolation", browserIsolations)
		if err != nil {
			return err
		}
		browser.Isolation = value
	}
	if data, ok := raw["mode"]; ok {
		value, err := parseEnumValue(data, "browser.mode", browserModes)
		if err != nil {
			return err
		}
		browser.Mode = value
	}
	if data, ok := raw["approval_hosts"]; ok {
		hosts, err := parseHostList(data, "browser.approval_hosts")
		if err != nil {
			return err
		}
		browser.ApprovalHosts = hosts
	}
	if err := parseBrowserRuntimeOptions(raw, browser); err != nil {
		return err
	}
	if data, ok := raw["critical_actions"]; ok {
		actions, err := parseActionList(data, "browser.critical_actions")
		if err != nil {
			return err
		}
		browser.CriticalActions = actions
	}
	if data, ok := raw["network"]; ok {
		network, err := parseNetworkConfig(data)
		if err != nil {
			return err
		}
		browser.Network = network
	}
	return nil
}

func parseBrowserEngineValue(data json.RawMessage) (string, error) {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return "", fmt.Errorf("parse JSON config browser.engine: %w", err)
	}
	if _, ok := browserEngines[value]; !ok {
		return "", fmt.Errorf(
			"validate config browser.engine: unsupported value %q: %w",
			value,
			ErrUnknownBrowserEngine,
		)
	}
	return value, nil
}

func rawHas(raw map[string]json.RawMessage, field string) bool {
	_, ok := raw[field]
	return ok
}

func parseBrowserRuntimeOptions(raw map[string]json.RawMessage, browser *BrowserConfig) error {
	if data, ok := raw["engine"]; ok {
		value, err := parseBrowserEngineValue(data)
		if err != nil {
			return err
		}
		browser.Engine = value
	}
	if data, ok := raw["image"]; ok {
		if err := json.Unmarshal(data, &browser.Image); err != nil {
			return fmt.Errorf("parse JSON config browser.image: %w", err)
		}
		if strings.TrimSpace(browser.Image) == "" {
			return fmt.Errorf("validate config browser.image: must not be empty")
		}
	}
	if data, ok := raw["seccomp_profile"]; ok {
		if err := json.Unmarshal(data, &browser.SeccompProfile); err != nil {
			return fmt.Errorf("parse JSON config browser.seccomp_profile: %w", err)
		}
		if strings.TrimSpace(browser.SeccompProfile) == "" {
			return fmt.Errorf("validate config browser.seccomp_profile: must not be empty")
		}
	}
	return nil
}

func parseNetworkConfig(data json.RawMessage) (NetworkConfig, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return NetworkConfig{}, fmt.Errorf("parse JSON config browser.network: %w", err)
	}
	if raw == nil {
		return NetworkConfig{}, fmt.Errorf("parse JSON config browser.network: must be an object")
	}
	if err := rejectUnsupportedConfigFields(raw, map[string]struct{}{
		"allow_hosts": {},
		"allow_ports": {},
	}, "browser.network"); err != nil {
		return NetworkConfig{}, err
	}

	var network NetworkConfig
	if data, ok := raw["allow_hosts"]; ok {
		hosts, err := parseHostList(data, "browser.network.allow_hosts")
		if err != nil {
			return NetworkConfig{}, err
		}
		network.AllowHosts = hosts
	}
	if data, ok := raw["allow_ports"]; ok {
		ports, err := parsePortList(data, "browser.network.allow_ports")
		if err != nil {
			return NetworkConfig{}, err
		}
		network.AllowPorts = ports
	}
	return network, nil
}

func parseFileAuditOptions(data json.RawMessage) (AuditConfig, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return AuditConfig{}, fmt.Errorf("parse JSON config audit: %w", err)
	}
	if raw == nil {
		return AuditConfig{}, fmt.Errorf("parse JSON config audit: must be an object")
	}
	if err := rejectUnsupportedConfigFields(raw, map[string]struct{}{
		"max_bytes": {},
		"retention": {},
	}, "audit"); err != nil {
		return AuditConfig{}, err
	}

	var audit AuditConfig
	if data, ok := raw["max_bytes"]; ok {
		value, err := parseNonNegativeConfigInt64(data, "audit.max_bytes")
		if err != nil {
			return AuditConfig{}, err
		}
		audit.MaxBytes = value
	}
	if data, ok := raw["retention"]; ok {
		value, err := parseConfigDuration(data, "audit.retention")
		if err != nil {
			return AuditConfig{}, err
		}
		audit.Retention = value
	}
	return audit, nil
}

func parseEnumValue(data json.RawMessage, field string, allowed map[string]struct{}) (string, error) {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return "", fmt.Errorf("parse JSON config %s: %w", field, err)
	}
	if _, ok := allowed[value]; !ok {
		return "", fmt.Errorf("validate config %s: unsupported value %q", field, value)
	}
	return value, nil
}

func parseHostList(data json.RawMessage, field string) ([]string, error) {
	var hosts []string
	if err := json.Unmarshal(data, &hosts); err != nil {
		return nil, fmt.Errorf("parse JSON config %s: %w", field, err)
	}
	for _, host := range hosts {
		if err := validateHostValue(host); err != nil {
			return nil, fmt.Errorf("validate config %s: %w", field, err)
		}
	}
	return hosts, nil
}

func validateHostValue(host string) error {
	host = strings.TrimSpace(host)
	if host == "" {
		return fmt.Errorf("host must not be empty")
	}
	if strings.ContainsAny(host, "/:@?#\\") || strings.Contains(host, "://") {
		return fmt.Errorf("host %q must not contain a scheme, path, port, or userinfo", host)
	}
	if strings.ContainsAny(host, " \t\r\n") {
		return fmt.Errorf("host %q must not contain whitespace", host)
	}
	return nil
}

func parseActionList(data json.RawMessage, field string) ([]string, error) {
	var actions []string
	if err := json.Unmarshal(data, &actions); err != nil {
		return nil, fmt.Errorf("parse JSON config %s: %w", field, err)
	}
	for _, action := range actions {
		if _, ok := criticalActions[action]; !ok {
			return nil, fmt.Errorf("validate config %s: unsupported action %q", field, action)
		}
	}
	return actions, nil
}

func parsePortList(data json.RawMessage, field string) ([]int, error) {
	var ports []int
	if err := json.Unmarshal(data, &ports); err != nil {
		return nil, fmt.Errorf("parse JSON config %s: %w", field, err)
	}
	for _, port := range ports {
		if port < 1 || port > 65535 {
			return nil, fmt.Errorf("validate config %s: port %d must be between 1 and 65535", field, port)
		}
	}
	return ports, nil
}
