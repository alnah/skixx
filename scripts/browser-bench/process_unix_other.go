//go:build !windows && !linux && !darwin

package main

import (
	"context"
	"fmt"
	"os/exec"
)

func readProcessTable(ctx context.Context) ([]processInfo, error) {
	//nolint:gosec // ps is a fixed local process-table command.
	command := exec.CommandContext(ctx, "ps", "-ax", "-o", "pid=,ppid=,rss=,time=")
	output, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("sample process table with ps: %w", err)
	}
	return parsePSOutput(string(output)), nil
}
