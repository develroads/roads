package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// most is what a worker's build cache may grow by, over what the tests without a fault have built, before it begins anew from that. With four
// workers it is 2 GiB and one fault each. (72 faults, one worker, the old way beside it: the machine's cache grew by 788 MB and by nothing, the run
// itself held at most 926 MB, and took 1427 s where the old took 1356.) What the fault-free tests have built is there once: the workers' caches have links to it.
const most = 512 << 20

// marker is a file in a run's directory, with the machine and the process whose it is. It goes last.
const marker = ".faults-run"

// cacheOf is the build cache of the copy in dir, beside it.
func cacheOf(dir string) string { return dir + ".cache" }

// named is the name of a run's directory: whose it is, a checkout's, and the process. What comes back into a directory that was taken away has no
// marker, and has this.
var namedRE = regexp.MustCompile(`^faults-(?:.+)-([0-9]+)-[0-9]+$`)

// place makes a run's directory in temp.
func place(temp string) (string, error) {
	here, err := os.Getwd()
	if err != nil {
		return "", err
	}
	top, err := os.MkdirTemp(temp, fmt.Sprintf("faults-%s-%d-", strings.ReplaceAll(filepath.Base(here), "*", "_"), os.Getpid()))
	if err != nil {
		return "", err
	}
	host, err := os.Hostname()
	return top, errors.Join(err, os.WriteFile(filepath.Join(top, marker), fmt.Appendf(nil, "%d %s\n", os.Getpid(), host), 0o644))
}

// remove takes a run's directory away. The marker goes once all else has gone: a removal that is cut short is ended by the next run.
func remove(top string) error {
	all, err := os.ReadDir(top)
	for _, e := range all {
		if e.Name() != marker {
			err = errors.Join(err, cleared(filepath.Join(top, e.Name())))
		}
	}
	if err != nil {
		return err
	}
	return os.RemoveAll(top)
}

// sweep takes away what killed runs have left in temp: the directories that have our marker, of this machine,
// or our name and no marker, whose process is known to have ended.
func sweep(temp string) {
	here, err := os.Hostname()
	if err != nil {
		return
	}
	all, _ := filepath.Glob(filepath.Join(temp, "faults*"))
	for _, dir := range all {
		var pid int
		var host string
		b, err := os.ReadFile(filepath.Join(dir, marker))
		if n, _ := fmt.Sscanf(string(b), "%d %s\n", &pid, &host); errors.Is(err, os.ErrNotExist) {
			st, err := os.Stat(dir)
			w := namedRE.FindStringSubmatch(filepath.Base(dir))
			if err != nil || w == nil || time.Since(st.ModTime()) < time.Hour { // a young one may be about to have its marker
				continue
			}
			pid, _ = strconv.Atoi(w[1])
		} else if n != 2 || host != here {
			continue
		}
		if pid <= 0 {
			continue
		}
		if p, err := os.FindProcess(pid); err != nil || !errors.Is(p.Signal(syscall.Signal(0)), os.ErrProcessDone) {
			continue // it runs, or nobody can tell
		}
		if err := remove(dir); err != nil {
			fmt.Printf("faults: what a killed run has left stays: %v\n", err)
		}
	}
}

// onSignal does what is to be done when the run is stopped, and ends it. The function that it gives takes that back.
func onSignal(do func()) (stop func()) {
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		if _, ok := <-c; ok {
			do()
			os.Exit(130)
		}
	}()
	return func() { signal.Stop(c); close(c) }
}

func sizeOf(dir string) (n int64, err error) {
	err = filepath.WalkDir(dir, func(_ string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() {
			return err
		}
		st, err := e.Info()
		if err == nil {
			n += st.Size()
		}
		return err
	})
	return n, err
}

// bound begins the cache of the copy in dir anew if it is larger than max. No build of that copy may run.
func bound(warm, dir string, max int64) error {
	n, err := sizeOf(cacheOf(dir))
	if err != nil || n <= max {
		return err
	}
	return renew(warm, dir)
}

// renew gives the copy in dir a cache that has what warm has, each file a link: it costs no room, and a file that is taken away or added in
// one is not in the other.
func renew(warm, dir string) error {
	to := cacheOf(dir)
	if err := os.RemoveAll(to); err != nil { // where it is a link to warm, the link
		return err
	}
	return linked(warm, to)
}

// begun is a cache that a run begins with; "": none. A test has one, or each of its runs would build the standard library.
var begun string

// linked gives to all that from has.
func linked(from, to string) error {
	return filepath.WalkDir(from, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, err := filepath.Rel(from, path)
		switch {
		case err != nil:
			return err
		case e.IsDir():
			return os.MkdirAll(filepath.Join(to, name), 0o755)
		}
		return os.Link(path, filepath.Join(to, name))
	})
}
