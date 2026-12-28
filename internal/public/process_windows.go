package public

import (
	"io/fs"
	"os"
)

// alive is whether a process of this number runs. It has not run on Windows yet.
func alive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err == nil {
		p.Release()
	}
	return err == nil
}

// mine is true: each user has a temporary directory of their own there.
func mine(fs.FileInfo) bool { return true }
