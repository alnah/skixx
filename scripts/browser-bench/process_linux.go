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
	statData, err := os.ReadFile(filepath.Join("/proc", name, "stat")) //nolint:gosec // PIDs come from /proc directory names.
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
	info := processInfo{
		PID: atoiOrZero(name), PPID: ppid,
		CPUSeconds: (utime + stime) / 100,
	}
	if status, statusErr := os.ReadFile(filepath.Join("/proc", name, "status")); statusErr == nil { //nolint:gosec // /proc PID path.
		for line := range strings.SplitSeq(string(status), "\n") {
			if strings.HasPrefix(line, "VmRSS:") {
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					value, parseErr := strconv.ParseInt(fields[1], 10, 64)
					if parseErr == nil {
						info.RSSBytes = value * 1024
					}
				}
			}
		}
	}
	if rollup, rollupErr := os.ReadFile(filepath.Join("/proc", name, "smaps_rollup")); rollupErr == nil { //nolint:gosec // /proc PID path.
		for line := range strings.SplitSeq(string(rollup), "\n") {
			if strings.HasPrefix(line, "Pss:") {
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					value, parseErr := strconv.ParseInt(fields[1], 10, 64)
					if parseErr == nil {
						pss := value * 1024
						info.PSSBytes = &pss
					}
				}
			}
		}
	}
	return info, nil
}

func atoiOrZero(raw string) int {
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0
	}
	return value
}
