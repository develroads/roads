// Package git asks git, and only where a file of its directory does not say it already: a hook runs at every commit.
package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Trunk is the branch everything lands on, in every repository of ours.
const Trunk = "trunk"

// Run runs git in root and gives what it printed, without the blanks around it.
func Run(root string, args ...string) (string, error) {
	out, err := Raw(root, args...)
	return strings.TrimSpace(out), err
}

// List is what git printed with -z: files' names, as they are.
func List(root string, args ...string) ([]string, error) {
	out, err := Raw(root, args...)
	if out == "" {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(out, "\x00"), "\x00"), err
}

// Raw is what git printed, to the byte.
func Raw(root string, args ...string) (string, error) { return ask(os.Environ(), root, args...) }

// patience is how long another machine may take to say what it has.
var patience = 10 * time.Minute

func ask(env []string, root string, args ...string) (string, error) {
	ctx := context.Background()
	remote := args[0] == "ls-remote" // the rest is on this machine, or a push, of which nobody would know whether it came through
	if remote {
		in, stop := context.WithTimeout(ctx, patience)
		defer stop()
		ctx = in
	}
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...)
	if remote {
		cmd.WaitDelay = 5 * time.Second // what git has begun goes on without it, and holds the ends
	}
	cmd.Env = append(env, "GIT_NO_REPLACE_OBJECTS=1", "GIT_OPTIONAL_LOCKS=0") // a commit is what its hash says, whatever git replace has put in its place; and who only looks locks nobody out
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			err = fmt.Errorf("no answer in %s", patience)
		} else if ee, ok := errors.AsType[*exec.ExitError](err); ok && len(ee.Stderr) > 0 {
			err = errors.New(strings.TrimSpace(string(ee.Stderr)))
		}
		for len(args) > 2 && args[0] == "-c" {
			args = args[2:]
		}
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return string(out), nil
}

// none is whether git said no by exit code 1 and without a word.
func none(err error) bool {
	ee, ok := errors.AsType[*exec.ExitError](err)
	return ok && ee.ExitCode() == 1
}

// Branch is the branch that is checked out, "" where there is none (a rebase, a bisect). It is read whole: git's short name of a branch
// is another where a tag has the same.
func Branch(root string) (string, error) {
	out, err := Run(root, "symbolic-ref", "-q", "HEAD")
	if none(err) {
		return "", nil
	}
	return strings.TrimPrefix(out, "refs/heads/"), err
}

// Cleanup is how git is set to clean a message.
type Cleanup struct {
	Comment string // how a line of comment begins; "auto" is git's own choice, message by message
	Mode    string // commit.cleanup, "" where it is not set
	Verbose bool   // commit.verbose
}

// Cleaning reads it.
func Cleaning(root string) (Cleanup, error) {
	c := Cleanup{Comment: "#"}
	all, err := List(root, "config", "-z", "--get-regexp", `^(core\.comment(char|string)|commit\.(cleanup|verbose))$`)
	if none(err) {
		return c, nil
	}
	for _, kv := range all { // in the order git reads them: the last one holds
		k, v, valued := strings.Cut(kv, "\n")
		switch k {
		case "core.commentchar", "core.commentstring":
			c.Comment = v
		case "commit.cleanup":
			c.Mode = v
		case "commit.verbose":
			c.Verbose = !valued || !slices.Contains([]string{"", "0", "false", "no", "off"}, strings.ToLower(v))
		}
	}
	return c, err
}

// Merging is whether git is in the middle of a merge in the checkout at root.
func Merging(root string) (bool, error) {
	dir := os.Getenv("GIT_DIR") // git sets it for a hook in a worktree
	if dir == "" {
		dir = filepath.Join(root, ".git")
		if b, err := os.ReadFile(dir); err == nil { // a worktree's: a file that names the directory, by its own place where it is relative
			dir = strings.TrimSpace(strings.TrimPrefix(string(b), "gitdir:"))
			if !filepath.IsAbs(dir) {
				dir = filepath.Join(root, dir)
			}
		}
	}
	_, err := os.Lstat(filepath.Join(dir, "MERGE_HEAD"))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// MergeBase is where HEAD left the branch base, here or at origin, whichever is newer: a trunk here that is behind origin's would count
// what others did as done here.
func MergeBase(root, base string) (string, error) {
	from := ""
	for _, ref := range []string{"refs/heads/" + base, "refs/remotes/origin/" + base} {
		at, err := Run(root, "merge-base", "HEAD", ref)
		if err != nil {
			continue
		}
		if from != "" {
			if _, err := Run(root, "merge-base", "--is-ancestor", from, at); err != nil {
				continue
			}
		}
		from = at
	}
	if from == "" {
		return "", fmt.Errorf("no commit is common with %s (a shallow clone?): what was changed cannot be told", base)
	}
	return from, nil
}
