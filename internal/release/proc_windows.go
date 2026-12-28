package release

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
	"unsafe"
)

// seize takes the lock on an open file, false where another process has it. It ends with the process, or with the file closed. What is locked is
// a byte far behind the text, which others read. NOT TESTED on a real Windows.
func seize(f *os.File) (bool, error) {
	const alone, atOnce, held = 2, 1, syscall.Errno(33) // LOCKFILE_EXCLUSIVE_LOCK, LOCKFILE_FAIL_IMMEDIATELY, ERROR_LOCK_VIOLATION
	at := syscall.Overlapped{Offset: 1 << 30}
	ok, _, err := syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx").Call(f.Fd(), alone|atOnce, 0, 1, 0, uintptr(unsafe.Pointer(&at)))
	if ok != 0 {
		return true, nil
	}
	if errors.Is(err, held) || errors.Is(err, syscall.ERROR_IO_PENDING) {
		return false, nil
	}
	return false, err
}

// yield has nothing to do here: no program has the file, and the lock ends when it is closed.
func yield(*os.File) {}

// hold does nothing here: a program is given no file but its three, and a git that outlives this process holds no turn.
func hold(*exec.Cmd, *os.File) {}

// gate is a gate's command. NOT TESTED on a real Windows: what the command has started may go on there once ctx has ended, and is not waited for.
func gate(ctx context.Context, args []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	if ctx.Done() != nil {
		cmd.WaitDelay = 5 * time.Second
	}
	return cmd
}
