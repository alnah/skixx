//go:build darwin && cgo

package main

/*
#include <libproc.h>
#include <mach/mach_time.h>
#include <sys/proc_info.h>
#include <unistd.h>
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"golang.org/x/sys/unix"
)

var (
	darwinTimebaseOnce sync.Once
	darwinNumer        uint32
	darwinDenom        uint32
)

func darwinTicksToSeconds(ticks uint64) float64 {
	darwinTimebaseOnce.Do(func() {
		var timebase C.mach_timebase_info_data_t
		if C.mach_timebase_info(&timebase) == 0 {
			darwinNumer = uint32(timebase.numer)
			darwinDenom = uint32(timebase.denom)
		}
	})
	if darwinNumer == 0 || darwinDenom == 0 {
		return 0
	}
	return float64(ticks) * float64(darwinNumer) / float64(darwinDenom) / 1e9
}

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
		var task C.struct_proc_taskallinfo
		taskPointer := unsafe.Pointer(&task)
		taskSize := C.int(unsafe.Sizeof(task))
		size := C.proc_pidinfo(C.int(pid), C.PROC_PIDTASKALLINFO, 0, taskPointer, taskSize)
		if size > 0 {
			info.RSSBytes = int64(task.ptinfo.pti_resident_size)
			info.CPUSeconds = darwinTicksToSeconds(
				uint64(task.ptinfo.pti_total_user) + uint64(task.ptinfo.pti_total_system),
			)
		}
		result = append(result, info)
	}
	if len(result) == 0 {
		return nil, errors.New("darwin process table is empty")
	}
	return result, nil
}
