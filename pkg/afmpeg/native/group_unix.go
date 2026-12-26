//go:build unix

package native

import (
	"os"
	"os/exec"
	"syscall"

	"gitlab.com/phpboyscout/go/errors"
)

// ownGroup makes cancelling cmd kill the processes it started as well.
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}

		return err //nolint:wrapcheck // os/exec wraps it
	}
}
