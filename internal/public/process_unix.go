//go:build unix

package public

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// alive is whether a process of this number runs, whoever's it is.
func alive(pid int) bool { return !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }

// mine is whether a file is this user's.
func mine(st fs.FileInfo) bool {
	s, ok := st.Sys().(*syscall.Stat_t)
	return ok && int(s.Uid) == os.Getuid()
}
