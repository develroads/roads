package release

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/develroads/roads/internal/git"
)

// queue is how long a landing waits for its turn. A test has less of it.
var queue = 10 * time.Minute

// turn is this landing's alone: until done, no other one looks at trunk's checkout or moves it. Two git merges in one checkout leave files
// that neither knows of. The gates run without it. The system gives it back where this process ends, however it ends.
func (r *Repo) turn(ctx context.Context, ps *Problems, branch string) (done func()) {
	if r.mine != nil {
		return func() {}
	}
	common, err := r.clone()
	name := filepath.Join(common, "roads", "turn")
	var f *os.File
	if err == nil {
		if err = os.MkdirAll(filepath.Dir(name), 0o755); err == nil {
			f, err = os.OpenFile(name, os.O_RDWR|os.O_CREATE, 0o644) // it is never taken away: another may wait at it
		}
	}
	if ps.failed(err, "see what is wrong with that file") {
		return func() {}
	}
	for begun, told := time.Now(), false; ; {
		got, err := seize(f)
		if ps.failed(err, "see what is wrong with that file") {
			break
		} else if got {
			f.Truncate(0)
			f.WriteAt(fmt.Appendf(nil, "process %d, that lands %s, since %s", os.Getpid(), branch, time.Now().UTC().Format(time.RFC3339)), 0) // for people; the lock is what holds
			r.mine = f
			return func() { r.mine = nil; yield(f); f.Close() }
		}
		b, _ := io.ReadAll(io.NewSectionReader(f, 0, 1000))
		if !told {
			told = true
			r.line("== %s waits for its turn: it is of %s", branch, b)
		}
		if time.Since(begun) > queue || ctx.Err() != nil {
			ps.tell("see what that one does. Once it is done, or stopped, run this again: it goes on where it was", "%s is moved by one landing at a time, and it is the turn of %s", git.Trunk, b)
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	f.Close()
	return func() {}
}
