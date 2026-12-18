package freeze

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// This variant is private to the root snapshot guard. Generic volume guards
// keep their existing reap-before-resume protocol. A killed root writer may
// need its origin resumed to finish uninterruptible kernel I/O and be reaped.
// SIGKILL precedes the first resume, so it cannot return to userspace and
// initiate another suspend; the final check also covers an in-flight ioctl.
func superviseRootCommand(ctx context.Context, cmd *exec.Cmd, cleanup func() error) (result error) {
	var cancellationCleanup error
	defer func() { result = errors.Join(result, cancellationCleanup, cleanup()) }()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		killErr := unix.Kill(-cmd.Process.Pid, unix.SIGKILL)
		if errors.Is(killErr, unix.ESRCH) {
			killErr = os.ErrProcessDone
		}
		if killErr != nil && !errors.Is(killErr, os.ErrProcessDone) {
			// Never resume while an unconfirmed live writer can suspend again.
			return killErr
		}
		cancellationCleanup = cleanup()
		return killErr
	}
	cmd.WaitDelay = 200 * time.Millisecond
	// exec.Cmd.Wait joins its context watcher before returning. Reading the
	// watcher's cleanup result after Run therefore needs no additional goroutine.
	return errors.Join(cmd.Run(), ctx.Err())
}
