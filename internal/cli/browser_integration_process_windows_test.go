//go:build browser && windows

package cli

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const windowsStillActive uint32 = 259

func init() {
	browserIntegrationPoll = 250 * time.Millisecond
}

func readProcessTable(t *testing.T) map[int]processEntry {
	t.Helper()

	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		t.Fatalf("read process table: %v", err)
	}
	defer func() { _ = windows.CloseHandle(snapshot) }()

	table := map[int]processEntry{}
	var raw windows.ProcessEntry32
	raw.Size = uint32(unsafe.Sizeof(raw))
	if err := windows.Process32First(snapshot, &raw); err != nil {
		t.Fatalf("read process table: %v", err)
	}
	for {
		pid := int(raw.ProcessID)
		if pid > 0 {
			command := processCommandLine(raw.ProcessID)
			if command == "" {
				command = windows.UTF16ToString(raw.ExeFile[:])
			}
			table[pid] = processEntry{
				PID:     pid,
				PPID:    int(raw.ParentProcessID),
				Command: command,
			}
		}
		err := windows.Process32Next(snapshot, &raw)
		if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
			break
		}
		if err != nil {
			t.Fatalf("read process table: %v", err)
		}
	}
	return table
}

func processCommandLine(pid uint32) string {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer func() { _ = windows.CloseHandle(handle) }()

	var size uint32
	_ = windows.NtQueryInformationProcess(
		handle, windows.ProcessCommandLineInformation, nil, 0, &size,
	)
	if size == 0 {
		return ""
	}
	buffer := make([]byte, size)
	if err := windows.NtQueryInformationProcess(
		handle,
		windows.ProcessCommandLineInformation,
		unsafe.Pointer(&buffer[0]),
		size,
		&size,
	); err != nil {
		return ""
	}
	line := (*windows.NTUnicodeString)(unsafe.Pointer(&buffer[0]))
	if line.Buffer == nil || line.Length == 0 {
		return ""
	}
	return windows.UTF16ToString(unsafe.Slice(line.Buffer, line.Length/2))
}

func processRunning(entry processEntry) bool {
	return entry.PID > 0 && processAlive(entry.PID)
}

func processAlive(pid int) bool {
	if pid <= 0 || uint64(pid) > uint64(^uint32(0)) {
		return false
	}
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer func() { _ = windows.CloseHandle(handle) }()

	var exitCode uint32
	if err := windows.GetExitCodeProcess(handle, &exitCode); err != nil {
		return false
	}
	return exitCode == windowsStillActive
}

func assertProcessGroup(*testing.T, processEntry) {}

func hardKillDaemon(t *testing.T, pid int) {
	t.Helper()

	if err := terminateProcess(pid); err != nil {
		t.Fatalf("kill daemon: %v", err)
	}
}

func terminateDaemon(pid int) error {
	return terminateProcess(pid)
}

func terminateChrome(pid int) error {
	return terminateProcess(pid)
}

func terminateProcess(pid int) error {
	if pid <= 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Do not use /T: the leakless guard must observe the daemon socket close and kill Chrome itself.
	//nolint:gosec // The command is fixed and the PID is supplied by the test state.
	output, err := exec.CommandContext(ctx, "taskkill", "/F", "/PID", strconv.Itoa(pid)).CombinedOutput()
	if err == nil || !processAlive(pid) {
		return nil
	}
	return fmt.Errorf("taskkill %d: %w: %s", pid, err, strings.TrimSpace(string(output)))
}
