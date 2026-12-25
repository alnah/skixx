//go:build !windows

package processguard

import "syscall"

func guardSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}
