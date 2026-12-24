//go:build !windows

package browser

import "syscall"

func moliSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true}
}
