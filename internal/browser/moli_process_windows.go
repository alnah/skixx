//go:build windows

package browser

import "syscall"

const browserCreateNewProcessGroup = 0x00000200

func browserSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: browserCreateNewProcessGroup}
}
