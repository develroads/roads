package public

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// What is read stands for a while in files, for gitleaks: also what is private. The directory is this user's alone, and carries the process
// that made it in its name. A file in it says that it is ours, of which process, and since when: a name alone may be anybody's notes.
const (
	tempName = "roads-public-"
	markName = "of-roads-public"
)

var markRE = regexp.MustCompile(`^roads public made this: process (\d+), since \d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ\n$`)

// temporary makes that directory; done takes it away. So does a signal that ends this process; what a kill leaves, the next run takes away.
func temporary() (dir string, done func(), err error) {
	sweep(os.TempDir())
	if dir, err = os.MkdirTemp("", fmt.Sprintf("%s%d-", tempName, os.Getpid())); err != nil {
		return "", nil, err
	}
	mark := fmt.Sprintf("roads public made this: process %d, since %s\n", os.Getpid(), time.Now().UTC().Format(time.RFC3339))
	if err = os.WriteFile(filepath.Join(dir, markName), []byte(mark), 0o600); err != nil {
		os.RemoveAll(dir)
		return "", nil, err
	}
	ends := make(chan os.Signal, 1)
	signal.Notify(ends, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		if s, ok := <-ends; ok {
			os.RemoveAll(dir)
			code := 1
			if n, ok := s.(syscall.Signal); ok {
				code = 128 + int(n)
			}
			os.Exit(code)
		}
	}()
	return dir, func() {
		signal.Stop(ends)
		close(ends)
		os.RemoveAll(dir)
	}, nil
}

// sweep takes away what runs that are no more have left in temp: directories of this name, of this user, with our mark, whose process is gone.
func sweep(temp string) {
	all, _ := os.ReadDir(temp)
	for _, e := range all {
		rest, is := strings.CutPrefix(e.Name(), tempName)
		number, _, _ := strings.Cut(rest, "-")
		pid, err := strconv.Atoi(number)
		dir := filepath.Join(temp, e.Name())
		if is && err == nil && e.IsDir() && marked(dir, number) && !alive(pid) {
			os.RemoveAll(dir)
		}
	}
}

// marked is whether dir is this user's, and has the mark of the process with that number.
func marked(dir, number string) bool {
	for _, p := range []string{dir, filepath.Join(dir, markName)} {
		if st, err := os.Lstat(p); err != nil || !mine(st) || p != dir && (!st.Mode().IsRegular() || st.Size() > 200) {
			return false
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, markName))
	m := markRE.FindSubmatch(b)
	return m != nil && string(m[1]) == number
}
