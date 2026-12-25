package cli

import (
	"fmt"
	"strings"

	"github.com/alnah/skixx/internal/limits"
	"github.com/alnah/skixx/internal/webfetch"
)

// configHelpTopic is the help topic that documents the JSON config file.
const configHelpTopic = "config"

// newConfigHelp renders the config help topic: the JSON file shape, the
// browser.mode values, and every non-secret key Skixx accepts. The mode list,
// limit bounds, and default text budget come from the same values help and
// validation use, so the topic cannot drift. It never loads a config file or a
// runtime dependency.
func newConfigHelp() string {
	return fmt.Sprintf(`skixx config - Configuration file format

Usage:
  skixx --config PATH <command>

File:
  JSON object holding non-secret settings only. Unknown fields fail.
  Skixx loads the file only when --config PATH is passed.
  Precedence: flags, then the --config file, then environment and defaults.

browser:
  browser.bin: string, browser executable path
  browser.engine: moli, obscura, chrome (default moli)
  browser.backend: auto, podman, docker
  browser.isolation: container, host
  browser.isolation=host: explicit fallback when no container runtime is available
  browser.mode: %s (default readonly; restart a running daemon to reload)
  browser.approval_hosts: array of host names approved in approval mode
  browser.critical_actions: array of download, input, connect
  browser.image: string, browser container image
  browser.seccomp_profile: string, browser seccomp profile path
  browser.network.allow_hosts: array of host names
  browser.network.allow_ports: array of ports

limits:
  limits.timeout: duration string such as 30s; 0 disables the deadline
  limits.limit: integer from %d to %d
  limits.max_bytes: integer greater than 0
  limits.max_text_bytes: integer greater than 0; extracted page and PDF text ceiling, %d bytes (%d KiB) by default
  limits.retries: integer at least 0
  limits.retry_base: duration greater than 0
  limits.retry_max: duration greater than 0 and at least limits.retry_base

audit:
  audit.max_bytes: integer at least 0
  audit.retention: duration string

Example:
{
  "browser": {
    "mode": "approval",
    "approval_hosts": ["example.com"]
  },
  "limits": {
    "timeout": "30s",
    "limit": 10,
    "max_bytes": 26214400,
    "max_text_bytes": 200000,
    "retries": 2,
    "retry_base": "500ms",
    "retry_max": "5s"
  }
}
`, strings.Join(browserModes, ", "), limits.MinLimit, limits.MaxLimit,
		webfetch.TextBudgetBytes, webfetch.TextBudgetBytes/1024)
}
