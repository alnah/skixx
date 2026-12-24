//go:build windows

package browser

import "syscall"

const moliCreateNewProcessGroup = 0x00000200

func moliSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: moliCreateNewProcessGroup}
}
