package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/alnah/skixx/internal/supervisor"
)

var daemonCommandBuilder = daemonCommand

func startDaemonProcess(ctx context.Context, spec supervisor.DaemonSpec) error {
	command, err := daemonCommandBuilder(ctx, spec)
	if err != nil {
		return err
	}
	if err := command.Start(); err != nil {
		return fmt.Errorf("start daemon process: %w", err)
	}
	if err := command.Process.Release(); err != nil {
		return fmt.Errorf("release daemon process: %w", err)
	}
	return nil
}

func daemonCommand(ctx context.Context, spec supervisor.DaemonSpec) (*exec.Cmd, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	executable, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("resolve executable: %w", err)
	}

	args := []string{"daemon", "run", "--runtime-dir", spec.RuntimeDir}
	if spec.BrowserBin != "" {
		args = append(args, "--browser-bin", spec.BrowserBin)
	}

	//nolint:gosec,noctx // Executable is os.Executable and the daemon must outlive the CLI context.
	command := exec.Command(executable, args...)
	command.SysProcAttr = daemonSysProcAttr()
	environment, err := daemonEnvironmentWithSpec(os.Environ(), spec)
	if err != nil {
		return nil, err
	}
	command.Env = environment
	return command, nil
}

var daemonEnvironmentAllowlist = map[string]struct{}{
	"PATH":                    {},
	"HOME":                    {},
	"USERPROFILE":             {},
	"USER":                    {},
	"LOGNAME":                 {},
	"SHELL":                   {},
	"TMPDIR":                  {},
	"TMP":                     {},
	"TEMP":                    {},
	"SYSTEMDRIVE":             {},
	"SYSTEMROOT":              {},
	"WINDIR":                  {},
	"COMSPEC":                 {},
	"PATHEXT":                 {},
	"HOMEDRIVE":               {},
	"HOMEPATH":                {},
	"USERNAME":                {},
	"USERDOMAIN":              {},
	"COMPUTERNAME":            {},
	"PROCESSOR_ARCHITECTURE":  {},
	"NUMBER_OF_PROCESSORS":    {},
	"OS":                      {},
	"PROGRAMDATA":             {},
	"ALLUSERSPROFILE":         {},
	"PROGRAMFILES":            {},
	"PROGRAMFILES(X86)":       {},
	"COMMONPROGRAMFILES":      {},
	"COMMONPROGRAMFILES(X86)": {},
	"COMMONPROGRAMW6432":      {},
	"PROGRAMW6432":            {},
	"LOCALAPPDATA":            {},
	"APPDATA":                 {},
	"LANG":                    {},
	"LC_ALL":                  {},
	"LC_CTYPE":                {},
	"DISPLAY":                 {},
	"WAYLAND_DISPLAY":         {},
	"XDG_RUNTIME_DIR":         {},
	"ROD_NO_SANDBOX":          {},
	"SKIXX_BROWSER_BIN":       {},
	"ROD_BROWSER_BIN":         {},
	"DOCKER_HOST":             {},
	"DOCKER_CONFIG":           {},
}

func daemonEnvironmentWithSpec(environment []string, spec supervisor.DaemonSpec) ([]string, error) {
	filtered := daemonEnvironment(environment)
	if spec.BrowserEngine == "" && spec.BrowserBackend == "" && spec.BrowserIsolation == "" &&
		spec.BrowserMode == "" && len(spec.BrowserApprovalHosts) == 0 &&
		len(spec.BrowserCriticalActions) == 0 && len(spec.BrowserAllowHosts) == 0 &&
		len(spec.BrowserAllowPorts) == 0 && spec.BrowserImage == "" &&
		spec.BrowserSeccompProfile == "" {
		return filtered, nil
	}
	data, err := json.Marshal(spec)
	if err != nil {
		return nil, fmt.Errorf("encode daemon spec: %w", err)
	}
	filtered = append(filtered, supervisor.DaemonSpecEnv+"="+string(data))
	return filtered, nil
}

func daemonEnvironment(environment []string) []string {
	filtered := make([]string, 0, len(environment))
	for _, entry := range environment {
		name, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if _, keep := daemonEnvironmentAllowlist[strings.ToUpper(name)]; keep {
			filtered = append(filtered, entry)
		}
	}
	return filtered
}
