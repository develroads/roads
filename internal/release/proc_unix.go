//go:build !windows

package release

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// seize takes the lock on an open file, false where another process has it. It ends with the process, or with the file closed.
func seize(f *os.File) (bool, error) {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EINTR) {
		return false, nil
	}
	return err == nil, err
}

// yield gives the lock back, also where a program still has the file open: a hook of git's may have left one running.
func yield(f *os.File) { syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }

// hold gives a program the open file: the lock on it ends when both have ended, or by yield.
func hold(cmd *exec.Cmd, f *os.File) { cmd.ExtraFiles = []*os.File{f} }

// gate is a gate's command. Where ctx can end, all that the command has started ends with it: a runner that is killed alone leaves its tests
// running, and a pipe open that is then waited for.
func gate(ctx context.Context, args []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	if ctx.Done() != nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
		cmd.WaitDelay = 5 * time.Second
	}
	return cmd
}
