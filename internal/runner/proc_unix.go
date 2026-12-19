//go:build unix

package runner

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// isolateProcessGroup runs the command in its own process group and makes
// cancellation (timeout or interrupt) kill the whole group. Test commands are
// usually wrappers (npx, gradlew, mvn, cargo); killing only the wrapper would
// leave the real test processes running after the run was abandoned.
func isolateProcessGroup(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error {
		err := syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}
