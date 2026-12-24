//go:build !windows

package processguard

import (
	"errors"
	"os"
	"syscall"
)

func terminateProcess(pid int) error {
	if pid <= 0 || pid == os.Getpid() {
		return errors.New("invalid browser pid")
	}
	err := syscall.Kill(-pid, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}
