//go:build darwin && !cgo

package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/unix"
)

const darwinProcInfoCallPIDInfo = 2
const darwinProcPIDTaskInfo = 4
const darwinProcPIDTaskInfoSize = 96

func readProcessTable(context.Context) ([]processInfo, error) {
	entries, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, fmt.Errorf("sample Darwin process table: %w", err)
	}
	result := make([]processInfo, 0, len(entries))
	for _, entry := range entries {
		pid := int(entry.Proc.P_pid)
		if pid <= 0 {
			continue
		}
		info := processInfo{PID: pid, PPID: int(entry.Eproc.Ppid)}
		var buffer [darwinProcPIDTaskInfoSize]byte
		//nolint:gosec // buffer is the documented proc_taskinfo size for libproc.
		returned, _, errno := unix.Syscall6(unix.SYS_PROC_INFO,
			darwinProcInfoCallPIDInfo, uintptr(pid), darwinProcPIDTaskInfo, 0,
			uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)))
		if errno == 0 && returned > 0 {
			info.RSSBytes = int64(binary.LittleEndian.Uint64(buffer[8:16]))
		}
		result = append(result, info)
	}
	if len(result) == 0 {
		return nil, errors.New("darwin process table is empty")
	}
	return result, nil
}
