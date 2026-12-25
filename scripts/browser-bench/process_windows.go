//go:build windows

package main

import (
	"context"
	"encoding/csv"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

func readProcessTable(ctx context.Context) ([]processInfo, error) {
	//nolint:gosec // tasklist is a fixed local process-table command.
	command := exec.CommandContext(ctx, "tasklist", "/FO", "CSV", "/NH")
	output, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("sample process table with tasklist: %w", err)
	}
	reader := csv.NewReader(strings.NewReader(string(output)))
	records, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("parse tasklist output: %w", err)
	}
	result := make([]processInfo, 0, len(records))
	for _, record := range records {
		if len(record) < 5 {
			continue
		}
		pid, pidErr := strconv.Atoi(strings.TrimSpace(record[1]))
		rss := parseTasklistMemory(record[4])
		if pidErr != nil || rss < 0 {
			continue
		}
		result = append(result, processInfo{PID: pid, RSSBytes: rss})
	}
	return result, nil
}

func parseTasklistMemory(raw string) int64 {
	value := strings.TrimSpace(raw)
	if value == "" {
		return -1
	}
	multiplier := int64(1)
	upper := strings.ToUpper(value)
	switch {
	case strings.HasSuffix(upper, " K"):
		value = strings.TrimSpace(value[:len(value)-1])
		multiplier = 1024
	case strings.HasSuffix(upper, "K"):
		value = strings.TrimSpace(value[:len(value)-1])
		multiplier = 1024
	case strings.HasSuffix(upper, " M"):
		value = strings.TrimSpace(value[:len(value)-1])
		multiplier = 1024 * 1024
	case strings.HasSuffix(upper, "M"):
		value = strings.TrimSpace(value[:len(value)-1])
		multiplier = 1024 * 1024
	}
	value = strings.Map(func(character rune) rune {
		if character >= '0' && character <= '9' {
			return character
		}
		return -1
	}, value)
	if value == "" {
		return -1
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return -1
	}
	return parsed * multiplier
}
