//go:build linux

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func readProcessTable(context.Context) ([]processInfo, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, fmt.Errorf("read /proc: %w", err)
	}
	result := make([]processInfo, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if _, err := strconv.Atoi(entry.Name()); err != nil {
			continue
		}
		info, err := readProcProcess(entry.Name())
		if err != nil {
			continue
		}
		result = append(result, info)
	}
	return result, nil
}

func readProcProcess(name string) (processInfo, error) {
	info, err := readProcStat(name)
	if err != nil {
		return processInfo{}, err
	}
	populateProcMemory(name, &info)
	return info, nil
}

func readProcStat(name string) (processInfo, error) {
	statPath := filepath.Join("/proc", name, "stat")
	statData, err := os.ReadFile(statPath) //nolint:gosec // PIDs come from /proc directory names.
	if err != nil {
		return processInfo{}, err
	}
	statText := string(statData)
	closeParen := strings.LastIndexByte(statText, ')')
	if closeParen < 0 || closeParen+2 >= len(statText) {
		return processInfo{}, errors.New("malformed proc stat")
	}
	fields := strings.Fields(statText[closeParen+2:])
	if len(fields) < 13 {
		return processInfo{}, errors.New("short proc stat")
	}
	ppid, err := strconv.Atoi(fields[1])
	if err != nil {
		return processInfo{}, err
	}
	utime, err := strconv.ParseFloat(fields[11], 64)
	if err != nil {
		return processInfo{}, err
	}
	stime, err := strconv.ParseFloat(fields[12], 64)
	if err != nil {
		return processInfo{}, err
	}
	return processInfo{
		PID: atoiOrZero(name), PPID: ppid,
		CPUSeconds: (utime + stime) / 100,
	}, nil
}

func populateProcMemory(name string, info *processInfo) {
	statusPath := filepath.Join("/proc", name, "status")
	status, statusErr := os.ReadFile(statusPath) //nolint:gosec // /proc PID path.
	if statusErr == nil {
		if value, found := procMemoryValue(status, "VmRSS:"); found {
			info.RSSBytes = value * 1024
		}
	}
	rollupPath := filepath.Join("/proc", name, "smaps_rollup")
	rollup, rollupErr := os.ReadFile(rollupPath) //nolint:gosec // /proc PID path.
	if rollupErr == nil {
		if value, found := procMemoryValue(rollup, "Pss:"); found {
			pss := value * 1024
			info.PSSBytes = &pss
		}
	}
}

func procMemoryValue(data []byte, prefix string) (int64, bool) {
	for line := range strings.SplitSeq(string(data), "\n") {
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return 0, false
		}
		value, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			return 0, false
		}
		return value, true
	}
	return 0, false
}

func atoiOrZero(raw string) int {
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0
	}
	return value
}
