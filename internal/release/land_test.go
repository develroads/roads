package release

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/develroads/roads/internal/config"
	"github.com/develroads/roads/internal/grammar"
	"github.com/develroads/roads/internal/release/lab"
)

const bye = "feat/ui/0001-say-bye"

// gated gives the lab a gate for landings, a shell's line. ran is where a gate notes what it saw.
func gated(l *lab.Lab, line string) {
	l.Helper()
	l.Settings(fmt.Sprintf(`{"name": "gate", "command": ["sh", "-c", %q]}`, line), `, "land": ["gate"]`)
	l.Commit("chore: a gate")
	l.Git("push", "-q", "origin", "trunk")
}

func ran(l *lab.Lab) string { return "git rev-parse HEAD >> '" + l.GitHub + "/ran'" }

// alone takes the origin away: what lands, lands here.
func alone(l *lab.Lab) { l.Helper(); l.Git("remote", "remove", "origin") }

// branched makes a branch with a commit in a worktree of its own, and gives its directory.
func branched(l *lab.Lab, branch, name, message string) (dir string) {
	l.Helper()
	dir = l.Dir + "-wt/" + name
	l.Git("worktree", "add", "-q", "-b", branch, dir, "trunk")
	adds(l, dir, name, message)
	return dir
}

func adds(l *lab.Lab, dir, name, message string) {
	l.Helper()
	l.Put(dir+"/"+name+".go", "package lib\n\n// "+name+" is said.\nconst "+name+" = 1\n")
	l.Put(dir+"/.changes/"+name+".md", "---\nkind: added\n---\n\n`"+name+"`.\n")
	l.Git("-C", dir, "add", "-A")
	l.Git("-C", dir, "commit", "-q", "-m", message)
}

const said = "feat(ui): say bye\n\nSomebody asked.\n\nSpec: 0001"

func land(l *lab.Lab, branch, message string) (Landed, Problems) {
	l.Helper()
	l.Setenv(Merge, "1")
	defer os.Unsetenv(Merge)
	return at(l).Land(Landing{branch, message, time.Minute})
}

// still wants trunk to be where it was, here and at origin.
func still(l *lab.Lab, name, was string) {
	l.Helper()
	if now := l.Git("rev-parse", "refs/heads/trunk"); now != was {
		l.Errorf("%s: trunk has moved: %s", name, l.Git("log", "--oneline", was+"..trunk"))
	}
	if now := l.Git("-C", l.Origin, "rev-parse", "refs/heads/trunk"); now != was {
		l.Errorf("%s: origin's trunk has moved to %s", name, now)
	}
}

func signalTo(pid int, s os.Signal) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Signal(s)
}

func quick(t *testing.T) {
	b, p, q, w := beat, poll, pause, queue
	beat, poll, queue = 20*time.Millisecond, 10*time.Millisecond, 15*time.Second
	t.Cleanup(func() { beat, poll, pause, queue = b, p, q, w })
}

// over wants the branch to have landed as one commit, and nothing of the landing to be left.
func over(l *lab.Lab, name, was string, d Landed) {
	l.Helper()
	trunk := l.Git("rev-parse", "refs/heads/trunk")
	if trunk != d.Commit || l.Git("rev-parse", trunk+"^") != was || !d.Landed || !d.Removed {
		l.Errorf("%s: trunk is %s on %s\n%+v", name, trunk, l.Git("rev-parse", trunk+"^"), d)
	}
	if s := branches(l); s != "trunk" {
		l.Errorf("%s: left: %s", name, s)
	}
	if s := l.Git("for-each-ref", "refs/roads") + l.Git("status", "--porcelain"); s != "" {
		l.Errorf("%s: left: %s", name, s)
	}
	if s := l.Git("worktree", "list"); strings.Contains(s, "\n") {
		l.Errorf("%s: left: %s", name, s)
	}
}

func TestLand(t *testing.T) {
	for _, origin := range []bool{false, true} {
		t.Run(fmt.Sprint(origin), func(t *testing.T) {
			l := lab.New(t)
			quick(t)
			gated(l, ran(l))
			was := l.Git("rev-parse", "trunk")
			dir := branched(l, bye, "Bye", said)
			l.Put(dir+"/.bin/x", "built")
			l.Git("config", "core.excludesFile", filepath.Join(l.GitHub, "ignored"))
			l.GitHubSays("ignored", ".bin/\n")
			tip := l.Git("rev-parse", bye)
			if !origin {
				alone(l)
			}
			seen := ""
			pause = func(at string) {
				if at == "shown" {
					seen = l.Git("-C", l.Origin, "for-each-ref", "--format=%(refname) %(objectname)")
				}
			}
			var told strings.Builder
			r := at(l)
			r.Say = &told
			t.Setenv(Merge, "1")
			d, ps := r.Land(Landing{bye, "", time.Minute})
			wants(t, "land", ps)
			over(l, "land", was, d)
			if want := "== this asks origin, " + r.origin(new(Problems)) + ", and by gh github.com\n"; origin != strings.HasPrefix(told.String(), want) {
				t.Errorf("whom it asks:\n%s", &told)
			}
			if s := l.Git("log", "-1", "--format=%B", "trunk"); s != said || d.Message != said+"\n" || d.Tip != tip {
				t.Errorf("%q\n%+v", s, d)
			}
			if s := l.Asked("ran"); s != d.Commit+"\n" {
				t.Errorf("the gate ran on %q, and %s landed", s, d.Commit)
			}
			if _, err := os.Stat("Bye.go"); err != nil {
				t.Error("trunk's checkout did not follow")
			}
			if !origin {
				if !strings.Contains(strings.Join(d.Notes, "\n"), "there is no origin") {
					t.Error(d.Notes)
				}
				return
			}
			if !strings.Contains(seen, "refs/heads/land/"+bye+" "+d.Commit) || !strings.Contains(seen, "refs/heads/trunk "+was) {
				t.Errorf("GitHub was asked with\n%s", seen)
			}
			if s := l.Git("-C", l.Origin, "for-each-ref", "--format=%(refname) %(objectname)"); s != "refs/heads/trunk "+d.Commit {
				t.Errorf("origin has\n%s", s)
			}
			if s := l.Asked("asked"); !strings.Contains(s, "head_sha="+d.Commit) || !strings.Contains(s, "commits/"+d.Commit+"/check-runs") {
				t.Errorf("GitHub was asked\n%s", s)
			}
		})
	}
}

// TestLandHere: trunk is checked out nowhere, and the branch is the one this checkout is on.
func TestLandHere(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, "true")
	was := l.Git("rev-parse", "trunk")
	l.Git("switch", "-qc", bye)
	adds(l, l.Dir, "Bye", said)
	d, ps := land(l, "", "")
	wants(t, "land", ps)
	if l.Git("rev-parse", "trunk") != d.Commit || l.Git("rev-parse", "trunk^") != was || !d.Landed || d.Removed {
		t.Errorf("%+v", d)
	}
	if s := strings.Join(d.Notes, "\n"); !strings.Contains(s, "main worktree") || l.Git("branch", "--show-current") != bye {
		t.Error(s)
	}
	l.Git("switch", "-q", "trunk") // and now it can go
	d, ps = land(l, bye, "")
	wants(t, "again", ps)
	over(l, "again", was, d)
	if d.Message != said+"\n\n" {
		t.Errorf("%q", d.Message)
	}
}

// TestLandNotPassed: a gate that failed, was killed, found the disk full or never ended is followed by no move of trunk, and is not remembered.
func TestLandNotPassed(t *testing.T) {
	if !noSpace.MatchString(syscall.ENOSPC.Error()) {
		t.Error("the words for ENOSPC are not known")
	}
	for name, v := range map[string]struct{ line, word string }{
		"fails":       {"exit 3", "exit status 3"},
		"killed":      {"kill -9 $$", "killed"},
		"disk":        {"echo There is not enough space on the disk. >&2; sleep 0.1; echo and more; exit 0", "said that the disk is full"},
		"disk, split": {"printf 'Not enough space '; sleep 0.1; printf 'on the disk'", "said that the disk is full"},
		"time":        {"sleep 60", "no end in 1s"},
		"time, deep":  {"(sleep 60; true) | cat; true", "no end in 1s"},
		"left behind": {"sleep 60 & true", "WaitDelay"},
		"writes":      {"echo x > lib.go", "changed while it was checked"},
		"not there":   {"exec ./none", "exit status 12"},
	} {
		t.Run(name, func(t *testing.T) {
			l := lab.New(t)
			quick(t)
			gated(l, v.line)
			was := l.Git("rev-parse", "trunk")
			branched(l, bye, "Bye", said)
			l.Setenv(Merge, "1")
			for range 2 {
				begun := time.Now()
				d, ps := at(l).Land(Landing{bye, "", time.Second})
				if refused(t, name, ps, v.word); d.Landed || len(ps) != 1 || time.Since(begun) > 40*time.Second {
					t.Errorf("%s\n%+v", words(ps), d)
				}
				still(l, name, was)
				if s := l.Git("-C", l.Origin, "branch"); s != "* trunk" {
					t.Errorf("origin has %q", s)
				}
			}
		})
	}
}

// TestLandStopped: who stops it at a terminal stops the gate too, with what that has started, and nothing moves. Nor does it after the gates.
func TestLandStopped(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, "sleep 60 & echo $! > '"+l.GitHub+"/pid'; wait; true")
	was := l.Git("rev-parse", "trunk")
	branched(l, bye, "Bye", said)
	here := make(chan os.Signal, 1) // the test outlives what Land does not take
	signal.Notify(here, syscall.SIGTERM)
	defer signal.Stop(here)
	go func() {
		for range 1000 {
			if l.Asked("pid") != "" {
				signalTo(os.Getpid(), syscall.SIGTERM)
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	d, ps := land(l, bye, "")
	if refused(t, "stopped", ps, "terminated"); d.Landed {
		t.Errorf("%+v", d)
	}
	still(l, "stopped", was)
	pid, err := strconv.Atoi(strings.TrimSpace(l.Asked("pid")))
	must(t, err)
	for i := 0; signalTo(pid, syscall.Signal(0)) == nil; i++ {
		if time.Sleep(20 * time.Millisecond); i > 200 {
			t.Fatal("what the gate has started goes on")
		}
	}

	l.Git("switch", "-q", "trunk")
	gated(l, "true")
	was = l.Git("rev-parse", "trunk")
	l.Git("-C", l.Dir+"-wt/Bye", "rebase", "-q", "trunk")
	pause = func(point string) {
		if point == "passed" {
			signalTo(os.Getpid(), syscall.SIGTERM)
			time.Sleep(200 * time.Millisecond) // until it is told
		}
	}
	alone(l)
	d, ps = land(l, bye, "")
	if refused(t, "stopped after the gates", ps, "stopped before trunk was moved"); d.Landed {
		t.Errorf("%+v", d)
	}
	still(l, "stopped after the gates", was)
}

// TestLandMoves: trunk, the branch or its worktree is another one by the time of the move. What was checked was not that.
func TestLandMoves(t *testing.T) {
	for _, origin := range []bool{false, true} {
		for _, when := range []string{"passed", "shown", "green", "noted"} {
			for _, what := range []string{"trunk", "branch", "file", "made", "memory", "origin"} {
				if !origin && (when == "shown" || when == "green" || what == "origin") {
					continue
				}
				name := fmt.Sprint(origin, " ", when, " ", what)
				t.Run(name, func(t *testing.T) {
					l := lab.New(t)
					quick(t)
					gated(l, "true")
					dir := branched(l, bye, "Bye", said)
					if !origin {
						alone(l)
					}
					was, word, theirs := l.Git("rev-parse", "trunk"), "", ""
					pause = func(at string) {
						if at != when {
							return
						}
						switch what {
						case "trunk":
							word = "trunk has moved since"
							was = l.Git("commit-tree", "-p", was, "-m", "other", was+"^{tree}")
							l.Git("push", "-q", l.Origin, was+":refs/heads/trunk")
							l.Git("update-ref", "refs/heads/trunk", was)
						case "origin":
							word = "trunk has moved since"
							theirs = l.Git("commit-tree", "-p", was, "-m", "other", was+"^{tree}")
							l.Git("push", "-q", l.Origin, theirs+":refs/heads/trunk")
						case "branch":
							word = bye + " has moved since"
							adds(l, dir, "More", "feat(ui): more\n\nSpec: 0001")
						case "file":
							word = "?? forgotten.go"
							l.Put(dir+"/forgotten.go", "package lib\n")
						case "made":
							word = "another run has made another commit"
							l.Git("update-ref", "refs/roads/land/"+bye, was)
						case "memory":
							word = "nothing remembers that"
							must(t, os.RemoveAll(l.Dir+"/.git/roads/release"))
						}
					}
					d, ps := land(l, bye, "")
					if refused(t, name, ps, word); d.Landed || word == "" {
						t.Errorf("%+v", d)
					}
					if theirs != "" {
						if s := l.Git("-C", l.Origin, "rev-parse", "refs/heads/trunk"); s != theirs {
							t.Errorf("origin's trunk is %s", s)
						}
						l.Git("-C", l.Origin, "update-ref", "refs/heads/trunk", was)
					}
					still(l, name, was)
				})
			}
		}
	}
}

// TestLandLease: origin's trunk moves after the last question, when the push begins. git itself sends nothing then.
func TestLandLease(t *testing.T) {
	for _, when := range []string{"land/", "/trunk :refs"} {
		l := lab.New(t)
		quick(t)
		gated(l, "true")
		branched(l, bye, "Bye", said)
		was := l.Git("rev-parse", "trunk")
		other := l.Git("commit-tree", "-p", was, "-m", "other", was+"^{tree}")
		l.Git("push", "-q", l.Origin, other+":refs/tags/other")
		path := os.Getenv("PATH")
		wrap(l, "git", "case \"$*\" in *' push '*'"+when+"'*) \"$real\" -C '"+l.Origin+"' update-ref refs/heads/trunk "+other+";; esac")
		d, ps := land(l, bye, "")
		t.Setenv("PATH", path)
		if refused(t, when, ps, "stale info"); d.Landed || l.Git("rev-parse", "trunk") != was || l.Git("-C", l.Origin, "rev-parse", "trunk") != other {
			t.Errorf("%s: %+v", when, d)
		}
		l.Git("fetch", "-q", "origin")
		d, ps = land(l, bye, "") // as it says
		wants(t, when+" again", ps)
		over(l, when+" again", other, d)
	}
}

// TestLandDropped: the line drops when origin is asked what it has. It is not said that nothing landed, and the next run finds out.
func TestLandDropped(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, ran(l))
	branched(l, bye, "Bye", said)
	was := l.Git("rev-parse", "trunk")
	flag, path := filepath.Join(l.GitHub, "pushed"), os.Getenv("PATH")
	wrap(l, "git", "case \"$*\" in *' push '*'/trunk :refs'*) touch '"+flag+"';; *ls-remote*) if [ -e '"+flag+"' ]; then echo line dropped >&2; exit 128; fi;; esac")
	d, ps := land(l, bye, "")
	wants(t, "no answer", ps, "it is not known whether origin's trunk is ")
	if d.Landed {
		t.Errorf("%+v", d)
	}
	t.Setenv("PATH", path)
	d, ps = land(l, bye, "")
	wants(t, "again", ps)
	over(l, "again", was, d)
	if n := strings.Count(l.Asked("ran"), "\n"); n != 1 {
		t.Errorf("the gate ran %d times", n)
	}
	// a push that nobody took
	branched(l, "feat/ui/0001-say-more", "More", said)
	wrap(l, "git", "case \"$*\" in *' push '*) exit 0;; esac")
	_, ps = land(l, "feat/ui/0001-say-more", "")
	wants(t, "not pushed", ps, "origin's land/feat/ui/0001-say-more is not there, and not ")
}

// TestLandGitHub: only an answer that is there, done and good, of all workflows and of that very commit, is followed by trunk.
func TestLandGitHub(t *testing.T) {
	good := lab.Workflows("completed", "success")
	for name, v := range map[string]struct{ workflows, runs, word string }{
		"none":         {lab.Workflows(), "", "has no .github/workflows/check.yml, and nothing else looks"},
		"open":         {lab.Workflows("completed", "success", "in_progress", ""), "", `"workflow 1" is not done: in_progress`},
		"failed":       {lab.Workflows("completed", "failure"), "", `"workflow 0" is not green: failure`},
		"cancelled":    {lab.Workflows("completed", "success", "completed", "cancelled"), "", `"workflow 1" is not green: cancelled`},
		"another's":    {strings.ReplaceAll(good, "THE COMMIT", strings.Repeat("a", 40)), "", "GitHub answered of another commit"},
		"not all":      {strings.Replace(good, `:1,`, `:2,`, 1), "", "GitHub has 2 runs"},
		"no JSON":      {"x", "", "gh api"},
		"check failed": {good, lab.Runs("completed", "failure"), `"check 0" is not green: failure`},
		"no check":     {good, lab.Runs(), "has no good check"},
	} {
		t.Run(name, func(t *testing.T) {
			l := lab.New(t)
			quick(t)
			gated(l, "true")
			branched(l, bye, "Bye", said)
			was := l.Git("rev-parse", "trunk")
			l.GitHubSays("workflows", v.workflows)
			if v.runs != "" {
				l.GitHubSays("runs", v.runs)
			}
			l.Setenv(Merge, "1")
			begun := time.Now()
			d, ps := at(l).Land(Landing{bye, "", 2 * time.Second})
			os.Unsetenv(Merge)
			if refused(t, name, ps, v.word); d.Landed || time.Since(begun) > 40*time.Second {
				t.Errorf("%s: after %s: %+v", name, time.Since(begun), d)
			}
			still(l, name, was)
			if open := strings.Contains(words(ps), "not waited for any longer"); open != (name == "open" || name == "no JSON") {
				t.Errorf("%s: waited for: %v\n%s", name, open, words(ps))
			}
		})
	}
}

// TestLandWaits: GitHub's answer is waited for, and asked once more before trunk moves.
func TestLandWaits(t *testing.T) {
	good := lab.Workflows("completed", "success")
	l := lab.New(t)
	quick(t)
	gated(l, "true")
	branched(l, bye, "Bye", said)
	was := l.Git("rev-parse", "trunk")
	l.GitHubSays("workflows", lab.Workflows("queued", ""))
	go func() {
		time.Sleep(time.Second)
		os.WriteFile(filepath.Join(l.GitHub, "workflows.new"), []byte(good), 0o644)
		os.Rename(filepath.Join(l.GitHub, "workflows.new"), filepath.Join(l.GitHub, "workflows"))
	}()
	pause = func(at string) {
		if at == "green" {
			l.GitHubSays("workflows", lab.Workflows("completed", "failure"))
		}
	}
	_, ps := land(l, bye, "")
	wants(t, "no longer green", ps, `"workflow 0" is not green: failure`)
	still(l, "no longer green", was)
	l.GitHubSays("workflows", good)
	quick(t)
	pause = func(string) {}
	d, ps := land(l, bye, "")
	wants(t, "green", ps)
	over(l, "green", was, d)
}

// TestLandTwo: two landings at once. One lands; the other is told, and lands on top of it when it is run again.
func TestLandTwo(t *testing.T) {
	for _, origin := range []bool{false, true} {
		for _, when := range []string{"passed", "noted"} {
			l := lab.New(t)
			quick(t)
			gated(l, "true")
			const more = "feat/ui/0001-say-more"
			branched(l, bye, "Bye", said)
			branched(l, more, "More", strings.Replace(said, "bye", "more", 1))
			if !origin {
				alone(l)
			}
			first := true
			var other Landed
			pause = func(at string) {
				if at == when && first {
					first = false
					var ps Problems
					other, ps = land(l, more, "")
					wants(t, "the other", ps)
					l.Setenv(Merge, "1")
				}
			}
			d, ps := land(l, bye, "")
			if refused(t, when, ps, "trunk has moved since"); d.Landed || l.Git("rev-parse", "trunk") != other.Commit {
				t.Errorf("%v %s: %+v", origin, when, d)
			}
			d, ps = land(l, bye, "")
			wants(t, "again", ps)
			over(l, "again", other.Commit, d)

			// the same branch twice
			branched(l, "feat/ui/0001-say-this", "This", said)
			path, made := os.Getenv("PATH"), filepath.Join(l.GitHub, "made")
			wrap(l, "git", "case \"$*\" in *commit-tree*) echo made >> '"+made+"';; esac")
			first = true
			pause = func(at string) {
				if at == when && first {
					first = false
					var ps Problems
					other, ps = land(l, "feat/ui/0001-say-this", "")
					wants(t, "the other, twice", ps)
					l.Setenv(Merge, "1")
				}
			}
			again, ps := land(l, "feat/ui/0001-say-this", "")
			if origin {
				refused(t, "twice", ps, "feat/ui/0001-say-this has moved since")
			} else { // both have made the very same commit, and it is there
				wants(t, "twice", ps)
				over(l, "twice", d.Commit, again)
			}
			l.Setenv("PATH", path)
			if n := strings.Count(l.Asked("made"), "made"); n != 1 { // two of one second would look the same
				t.Errorf("%v %s: the commit was made %d times", origin, when, n)
			}
			over(l, "twice, the other", d.Commit, other)
		}
	}
}

// TestLandTurn: one landing at a time looks at trunk's checkout and writes there. Another waits, and says for whom; it does not wait for ever, nor
// for one that was killed.
func TestLandTurn(t *testing.T) {
	const more = "feat/ui/0001-say-more"
	for _, how := range []string{"waits", "for ever", "is stopped", "killed"} {
		l := lab.New(t)
		quick(t)
		gated(l, "true")
		alone(l)
		branched(l, bye, "Bye", said)
		branched(l, more, "More", strings.Replace(said, "bye", "more", 1))
		was, path := l.Git("rev-parse", "trunk"), os.Getenv("PATH")
		in, on := filepath.Join(l.GitHub, "in"), filepath.Join(l.GitHub, "on")
		wrap(l, "git", "case \"$*\" in *' merge -q --ff-only'*) touch '"+in+"'; while [ ! -e '"+on+"' ]; do sleep 0.02; done;; esac")
		other := make(chan *exec.Cmd, 1)
		var say strings.Builder
		pause = func(at string) {
			if at != "noted" {
				return
			}
			me, err := os.Executable()
			must(t, err)
			cmd := exec.Command(me, "-test.run", "^TestKilledChild$")
			cmd.Env = append(os.Environ(), "KILL_AT=0", "KILL_IN="+l.Dir, "KILL_LANDS="+more, "LAB_PART=1", Merge+"=1")
			must(t, cmd.Start())
			t.Setenv("PATH", path)
			for i := 0; ; i++ {
				if _, err := os.Stat(in); err == nil {
					break
				}
				if time.Sleep(20 * time.Millisecond); i > 1500 {
					t.Fatal("the other does not move trunk")
				}
			}
			switch how {
			case "for ever":
				queue = 100 * time.Millisecond
			case "is stopped":
				signalTo(os.Getpid(), syscall.SIGTERM)
			case "killed":
				must(t, cmd.Process.Kill())
			}
			after := 8 * time.Second // the merge of a landing that was killed goes on
			if how == "waits" || how == "killed" {
				after = 500 * time.Millisecond
			}
			go func() { time.Sleep(after); os.WriteFile(on, nil, 0o644) }()
			other <- cmd
		}
		begun := time.Now()
		r := at(l)
		r.Say = &say
		l.Setenv(Merge, "1")
		_, ps := r.Land(Landing{bye, "", time.Minute})
		cmd := <-other
		who := fmt.Sprintf("process %d, that lands %s, since 2", cmd.Process.Pid, more)
		switch how {
		case "waits", "killed":
			wants(t, how, ps, "trunk has moved since")
		default:
			wants(t, how, ps, "trunk is moved by one landing at a time, and it is the turn of "+who)
			if now := l.Git("rev-parse", "trunk"); now != was {
				t.Errorf("%s: trunk has moved to %s", how, now)
			}
			l.GitHubSays("on", "")
		}
		if err := cmd.Wait(); (err == nil) != (how != "killed") {
			t.Errorf("%s: %v", how, err)
		}
		if s := "== " + bye + " waits for its turn: it is of " + who; strings.Count(say.String(), s) != 1 || time.Since(begun) > 40*time.Second {
			t.Errorf("%s, %s: %s", how, time.Since(begun), &say)
		}
		pause = func(string) {}
		for _, b := range []string{bye, more} {
			if l.Git("branch", "--list", b) != "" {
				_, ps = land(l, b, "")
				wants(t, how+", again", ps)
			}
		}
		if s := l.Git("status", "--porcelain") + branches(l) + l.Git("rev-list", "--count", was+"..trunk"); s != "trunk2" {
			t.Errorf("%s: %s", how, s)
		}
	}
}

// TestKilledChild is no test: it is the landing that TestLandKilled kills at the point that KILL_AT names.
func TestKilledChild(t *testing.T) {
	at, set := os.LookupEnv("KILL_AT")
	if !set {
		t.Skip("run by TestLandKilled")
	}
	n, _ := strconv.Atoi(at)
	beat, poll, queue = 20*time.Millisecond, 10*time.Millisecond, 15*time.Second
	pause = func(string) {
		if n--; n == 0 {
			signalTo(os.Getpid(), syscall.SIGKILL)
			select {}
		}
	}
	r := Repo{Root: os.Getenv("KILL_IN"), Say: os.Stderr, Public: Public{Hub: "file:///"}}
	r, err := r.committed()
	must(t, err)
	branch := bye
	if other, set := os.LookupEnv("KILL_LANDS"); set {
		branch = other
	}
	_, ps := r.Land(Landing{branch, "", time.Minute})
	wants(t, "land", ps)
}

// TestLandKilled: killed at any point, and run again, it lands as if nothing had been. trunk is at any time what it was, or the commit that
// has passed.
func TestLandKilled(t *testing.T) {
	me, err := os.Executable()
	must(t, err)
	for _, origin := range []bool{false, true} {
		points := 0
		for n := 1; ; n++ {
			l := lab.New(t)
			quick(t)
			gated(l, ran(l))
			branched(l, bye, "Bye", said)
			if !origin {
				alone(l)
			}
			was := l.Git("rev-parse", "trunk")
			cmd := exec.Command(me, "-test.run", "^TestKilledChild$")
			cmd.Env = append(os.Environ(), "KILL_AT="+strconv.Itoa(n), "KILL_IN="+l.Dir, "LAB_PART=1", Merge+"=1")
			var out bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &out
			err := cmd.Run()
			name := fmt.Sprint(origin, " ", n)
			if err == nil { // no such point any more
				break
			}
			if !strings.Contains(err.Error(), "killed") {
				t.Fatalf("%s: %v\n%s", name, err, &out)
			}
			points++
			passed := strings.TrimSpace(l.Asked("ran"))
			for _, now := range []string{l.Git("rev-parse", "trunk"), l.Git("-C", l.Origin, "rev-parse", "trunk")} {
				if now != was && now != passed {
					t.Errorf("%s: trunk is %s, and %s has passed", name, now, passed)
				}
			}
			d, ps := land(l, bye, "")
			if l.Git("branch", "--list", bye) == "" && len(ps) > 0 { // all of it was done
				refused(t, name, ps, "One of that name has landed, as "+passed)
				d = Landed{Commit: passed, Landed: true, Removed: true}
			} else {
				wants(t, name, ps)
			}
			over(l, name, was, d)
			if n := strings.Count(l.Asked("ran"), "\n"); n > 2 || n > 1 && points > 1 {
				t.Errorf("%s: the gate ran %d times", name, n)
			}
		}
		if want := map[bool]int{false: 6, true: 9}[origin]; points != want {
			t.Errorf("it was killed at %d points, and there are %d", points, want)
		}
	}
}

// TestLandHalfway: git itself is killed while it moves trunk: the files are there already, and trunk is not. The next run goes on.
func TestLandHalfway(t *testing.T) {
	for _, origin := range []bool{false, true} {
		l := lab.New(t)
		quick(t)
		gated(l, "true")
		branched(l, bye, "Bye", said)
		l.Put("lib.go", "package lib\n")
		l.Commit("chore: x")
		l.Git("push", "-q", "origin", "trunk")
		if !origin {
			alone(l)
		}
		was := l.Git("rev-parse", "trunk")
		hook := filepath.Join(l.Dir, ".git", "hooks", "reference-transaction")
		l.Put(hook, "#!/bin/sh\n[ \"$1\" = prepared ] || exit 0\nif grep -q ' refs/heads/trunk$'; then kill -9 $PPID; fi\n")
		must(t, os.Chmod(hook, 0o755))
		d, ps := land(l, bye, "")
		if refused(t, "halfway", ps, "trunk has not moved here"); d.Landed || l.Git("rev-parse", "trunk") != was || strings.Contains(words(ps), "Origin's trunk has "+d.Commit[:12]+": it has landed there") != origin || d.There != origin {
			t.Errorf("%+v\n%s", d, words(ps))
		}
		must(t, os.Remove(hook))
		os.Remove(filepath.Join(l.Dir, ".git", "refs", "heads", "trunk.lock"))
		os.Remove(filepath.Join(l.Dir, ".git", "HEAD.lock"))
		d, ps = land(l, bye, "")
		wants(t, "again", ps)
		over(l, "again", was, d)
	}

	// trunk here gets a commit of its own once origin's has moved
	l := lab.New(t)
	quick(t)
	gated(l, "true")
	branched(l, bye, "Bye", said)
	was := l.Git("rev-parse", "trunk")
	pause = func(at string) {
		if at == "sent" {
			l.Put("lib.go", "package lib\n")
			l.Commit("chore: x")
		}
	}
	d, ps := land(l, bye, "")
	if refused(t, "beside", ps, "trunk here has what "+d.Commit[:12]+" has not"); d.Landed {
		t.Errorf("%+v", d)
	}
	pause = func(string) {}
	l.Git("reset", "-q", "--hard", was)
	d, ps = land(l, bye, "")
	wants(t, "beside, again", ps)
	over(l, "beside, again", was, d)
}

// TestLandKilledMerge: git was killed when it had written files, and not its index. The next run says so, writes over nothing that is not the
// commit's, and goes on.
func TestLandKilledMerge(t *testing.T) {
	s := settle
	settle = 100 * time.Millisecond
	defer func() { settle, nap = s, time.Sleep }()
	for _, how := range []string{"whole", "cut", "staged"} {
		l := lab.New(t)
		quick(t)
		l.Put("old.go", "package lib\n")
		l.Put("it's old.txt", "x\n")
		gated(l, "true")
		dir := branched(l, bye, "Bye", said)
		l.Put(dir+"/lib.go", "package lib\n\n// Hello says it.\nfunc Hello() string { return \"other\" }\n")
		l.Put(dir+"/it's old.txt", "y\n")
		l.Put(dir+"/run.sh", "x\n")
		must(t, os.Chmod(dir+"/run.sh", 0o755))
		must(t, os.Symlink("lib.go", dir+"/link"))
		must(t, os.Remove(dir+"/old.go"))
		l.Git("-C", dir, "add", "-A")
		l.Git("-C", dir, "commit", "-qa", "--amend", "--no-edit")
		was, path := l.Git("rev-parse", "trunk"), os.Getenv("PATH")
		wrap(l, "git", "case \"$*\" in *' merge -q --ff-only'*) for f in lib.go Bye.go .changes/Bye.md \"it's old.txt\" run.sh; do \"$real\" show "+bye+":\"$f\" > \"$f\"; done; chmod +x run.sh; ln -s lib.go link; rm old.go; touch .git/index.lock; exit 137;; esac")
		_, ps := land(l, bye, "")
		wants(t, how, ps, "trunk has not moved here")
		t.Setenv("PATH", path)
		_, ps = land(l, bye, "")
		wants(t, how+", locked", ps, l.Dir+"/.git/index.lock is there: a git that writes in "+l.Dir+", where trunk is checked out, or one that was killed")
		if s := words(ps); !strings.Contains(s, "If none is: rm "+l.Dir+"/.git/index.lock, and run it again") {
			t.Error(s)
		}
		if how == "whole" { // a git that is done by then is only waited for
			settle = time.Minute
			nap = func(time.Duration) { os.Remove(l.Dir + "/.git/index.lock") } // gone while it is waited for, however slow the machine
		} else {
			must(t, os.Remove(".git/index.lock"))
		}
		switch how {
		case "cut":
			for _, name := range []string{"it's old.txt", "Bye.go", "old.go", "run.sh", "link"} {
				b, err := os.ReadFile(name)
				if name == "link" {
					must(t, os.Remove(name))
					must(t, os.Symlink("run.sh", name))
				} else if name == "run.sh" {
					must(t, os.Chmod(name, 0o644))
				} else {
					l.Put(name, "")
				}
				_, ps = land(l, bye, "")
				wants(t, how+", "+name, ps, "has of its own what this would write over: "+name)
				if s := words(ps); name == "it's old.txt" && !strings.Contains(s, "git -C "+l.Dir+` restore -- 'it'\''s old.txt' puts back what trunk has`) {
					t.Error(s)
				}
				switch {
				case name == "link":
					must(t, os.Remove(name))
					must(t, os.Symlink("lib.go", name))
				case name == "run.sh":
					must(t, os.Chmod(name, 0o755))
				case err != nil:
					must(t, os.Remove(name))
				default:
					l.Put(name, string(b))
				}
			}
		case "staged": // another text in the index is somebody's work
			b, err := os.ReadFile("lib.go")
			must(t, err)
			l.Put("lib.go", "package lib // staged\n")
			l.Git("add", "lib.go")
			l.Put("lib.go", string(b))
			_, ps = land(l, bye, "")
			wants(t, how, ps, "has of its own what this would write over: lib.go")
			l.Git("restore", "--staged", "lib.go")
		}
		d, ps := land(l, bye, "")
		wants(t, how+", again", ps)
		over(l, how, was, d)
		settle, nap = 100*time.Millisecond, time.Sleep
	}
}

func TestLandRefuses(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, ran(l))
	dir := branched(l, bye, "Bye", said)
	was := l.Git("rev-parse", "trunk")
	no := func(name, branch string, all ...string) {
		t.Helper()
		d, ps := land(l, branch, "")
		if wants(t, name, ps, all...); d.Landed {
			t.Errorf("%s: %+v", name, d)
		}
		still(l, name, was)
		if s := l.Asked("ran"); s != "" {
			t.Errorf("%s: a gate ran", name)
		}
	}
	no("trunk", "", "this checkout is on trunk")
	no("trunk, named", "trunk", "this checkout is on trunk")
	no("no branch", "feat/ui/0001-none", "there is no branch feat/ui/0001-none here")
	no("a commit", bye+"~1", "there is no branch")
	l.Git("tag", "v9", bye)
	no("a tag", "v9", "there is no branch v9 here")
	l.Git("branch", "-m", "trunk", "old")
	if d, ps := land(l, bye, ""); d.Commit != "" || !strings.Contains(words(ps), "there is no trunk here") {
		t.Errorf("no trunk: %s", words(ps))
	}
	l.Git("branch", "-m", "old", "trunk")

	for _, name := range []string{"refs/tags/" + l.Git("rev-parse", bye), "refs/heads/" + was, "refs/tags/trunk"} {
		l.Git("update-ref", name, was+"~1")
		no("a name", bye, "the ref "+name+" has the name of an object or of trunk")
		l.Git("update-ref", "-d", name)
	}
	l.Put(dir+"/forgotten.go", "package lib\n")
	no("untracked", bye, dir+" has what is not committed, and would not land:\n?? forgotten.go")
	must(t, os.Remove(dir+"/forgotten.go"))
	b, err := os.ReadFile(dir + "/lib.go")
	must(t, err)
	l.Put(dir+"/lib.go", string(b)+"\n// more\n")
	no("changed", bye, " M lib.go")
	for _, how := range []string{"assume-unchanged", "skip-worktree"} {
		l.Git("-C", dir, "update-index", "--"+how, "lib.go")
		no(how, bye, "told to overlook what has changed: lib.go")
		l.Git("-C", dir, "update-index", "--no-"+how, "lib.go")
	}
	l.Put(dir+"/lib.go", string(b))

	l.Git("-C", dir, "commit", "-q", "--allow-empty", "-m", "feat(ui): two\n\nSpec: 0001")
	exec.Command("git", "-C", dir, "rebase", "-q", "--exec", "false", "--force-rebase", "HEAD~1").Run()
	no("a rebase", bye, bye+" is in the middle of a rebase in "+dir)
	l.Git("-C", dir, "rebase", "--abort")
	l.Git("-C", dir, "reset", "-q", "--hard", "HEAD~1")

	// what is on trunk's checkout is not written over
	l.Put("Bye.go", "package mine\n")
	no("in the way", bye, l.Dir+", where trunk is checked out, has of its own what this would write over: Bye.go")
	l.GitHubSays("ignored", "Bye.go\n")
	l.Git("config", "core.excludesFile", filepath.Join(l.GitHub, "ignored"))
	no("in the way, ignored", bye, "write over: Bye.go")
	l.Git("config", "--unset", "core.excludesFile")
	must(t, os.Remove("Bye.go"))
	l.Git("worktree", "add", "-q", "--force", l.Dir+"-wt/two", "trunk")
	no("twice", bye, "trunk is checked out twice")
	l.Git("worktree", "remove", l.Dir+"-wt/two")

	l.Git("switch", "-q", "--orphan", "feat/ui/0001-other-root")
	l.Put("x", "x")
	l.Git("add", "x")
	l.Git("commit", "-qm", "feat(ui): x\n\nSpec: 0001")
	l.Git("switch", "-q", "trunk")
	no("no common commit", "feat/ui/0001-other-root", "have no commit in common")
	l.Git("branch", "feat/ui/0001-empty-one", "trunk")
	no("nothing", "feat/ui/0001-empty-one", "holds nothing that trunk has not")

	other := branched(l, "feat/ui/0001-other-hello", "Other", said)
	l.Put(other+"/lib.go", "package lib\n\n// Hello says it.\nfunc Hello() string { return \"other\" }\n")
	l.Git("-C", other, "commit", "-qa", "--amend", "--no-edit")
	l.Git("branch", "feat/ui/0001-to-and-fro", l.Git("commit-tree", "-p", "trunk", "-m", "feat(ui): x", "trunk^{tree}"))
	no("no difference", "feat/ui/0001-to-and-fro", "holds nothing that trunk has not")
	l.Put("lib.go", "package lib\n\n// Hello says it.\nfunc Hello() string { return \"mine\" }\n")
	no("in the way, changed", "feat/ui/0001-other-hello", "write over: lib.go")
	l.Commit("chore: mine")
	no2 := l.Git("rev-parse", "trunk")
	_, ps := land(l, "feat/ui/0001-other-hello", "")
	wants(t, "ahead of origin", ps, "trunk here has what origin's has not")
	l.Git("push", "-q", "origin", "trunk")
	was = no2
	no("a conflict", "feat/ui/0001-other-hello", "have changed the same lines: lib.go => bring it up to date where it is checked out, and run it again: git rebase trunk")
	l.Git("remote", "set-url", "origin", "git@github.com:example/archive.git")
	no("another origin", bye, "origin is git@github.com:example/archive.git")

	alone(l)
	wrap(l, "git", "case \"$*\" in *'log -z --reverse'*) printf x; exit 0;; esac")
	no("no log", bye, `git log: not understood: "x"`)
}

// TestLandAsks: what a landing asks of the commit itself, before a gate runs.
func TestLandAsks(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, ran(l))
	was := l.Git("rev-parse", "trunk")
	no := func(name, message string, all ...string) {
		t.Helper()
		d, ps := land(l, bye, message)
		if wants(t, name, ps, all...); d.Landed || l.Asked("ran") != "" {
			t.Errorf("%s: %+v", name, d)
		}
		still(l, name, was)
	}
	dir := branched(l, bye, "Bye", said)
	no("no spec", "feat(ui): say bye\n", "a feat says why, and this one does not", "a footer of the branch's commits is lost: Spec: 0001")
	no("grammar", "Say bye.\n\nSpec: 0001\n", "the subject is no <type>")
	no("a merge", "Merge branch 'x'\n\nSpec: 0001\n", "is no subject for trunk")
	no("a fixup", "fixup! feat(ui): say bye\n\nSpec: 0001\n", "is no subject for trunk")
	no("it breaks", "feat(ui)!: say bye\n\nSpec: 0001\nBREAKING CHANGE: x\n", "the message says that something breaks, and no new changeset does")
	l.Put(dir+"/.changes/Bye.md", "---\nkind: added\nbreaking: true\n---\n\nIt breaks.\n")
	l.Git("-C", dir, "commit", "-qa", "--amend", "--no-edit")
	no("it breaks, untold", "", "a changeset says that something breaks, and the message does not")
	l.Git("-C", dir, "rm", "-q", ".changes/Bye.md")
	l.Git("-C", dir, "commit", "-qa", "--amend", "--no-edit")
	no("no changeset", "", "the library changes without a changeset: Bye.go")
	l.Put(dir+"/.changes/Bye.md", "---\nkind: added\n---\n\nBye.\n")
	l.Put(dir+"/roads.json", `{"module": "`+lab.Module+`", "scopes": ["ui"], "gates": [{"name": "gate", "command": ["false"]}]}`)
	l.Git("-C", dir, "add", "-A")
	l.Git("-C", dir, "commit", "-q", "--amend", "--no-edit")
	no("no gate", "", "no gate is named for a landing")
	l.Put(dir+"/roads.json", `{"module": "`+lab.Module+`", "scopes": ["ui"], "gates": [{"name": "numbers", "record": "docs/numbers.txt"}], "land": ["numbers"]}`)
	l.Git("-C", dir, "commit", "-qa", "--amend", "--no-edit")
	no("a record", "", "gate numbers: docs/numbers.txt is not committed")
	l.Put(dir+"/roads.json", `{"module": "`+lab.Module+`", "scopes": ["ui"], "gates": [{"name": "gate", "command": ["true"]}, {"name": "a-release-s", "command": ["false"]}], "land": ["gate"]}`)
	l.Git("-C", dir, "commit", "-qa", "--amend", "--no-edit")
	d, ps := land(l, bye, "")
	wants(t, "other gates", ps)
	if s := strings.Join(d.Notes, "\n"); !strings.Contains(s, "the branch itself changes what a landing asks, from gate (sh -c git rev-parse HEAD") || !strings.Contains(s, "to gate (true)") {
		t.Error(s)
	}
}

// TestLandDecides: a branch that changes what the gates are made of is told so, with each file: a gate that it weakens is green.
func TestLandDecides(t *testing.T) {
	l := lab.New(t)
	quick(t)
	for name, text := range map[string]string{
		"moon.yml":                    "tasks:\n  a:\n    command: 'scripts/deep'\n",
		"sub/moon.yml":                "tasks:\n  a:\n    script: 'sh ./own.sh && cat ../notes.txt args.yml'\n",
		"sub/own.sh":                  "true\n",
		"notes.txt":                   "x\n",
		"sub/args.yml":                "x\n",
		"cmd/args/main.go":            "package main\n\nfunc main() {}\n",
		"scripts/gate.sh":             "exit 0\ncat \"$(dirname \"$0\")/limits.list\" \"$root/scripts/more.list\" ${root}/scripts/most.list\ngo run -race ./cmd/check x\ngo -C tools build -o x ./cmd/other\ngo vet ./internal/a\n# see README.md\n",
		"scripts/deep":                "exec scripts/deeper\n",
		"scripts/deeper":              "true\n",
		"scripts/limits.list":         "1\n",
		"scripts/more.list":           "1\n",
		"scripts/most.list":           "1\n",
		"scripts/nobodys.list":        "1\n",
		"cmd/check/main.go":           "package main\n\nfunc main() {}\n",
		"cmd/check/main_test.go":      "package main\n",
		"tools/cmd/other/main.go":     "package main\n\nfunc main() {}\n",
		"internal/a/a.go":             "package a\n",
		"README.md":                   "x\n",
		".moon/workspace.yml":         "x: 1\n",
		".prototools":                 "go = '1'\n",
		".githooks/pre-commit":        "true\n",
		".github/workflows/check.yml": "run: sh other.sh\nargs: [\"go\", \"run\", \"./cmd/args\"]\n",
		"other.sh":                    "true\n",
	} {
		l.Put(name, text)
	}
	gated(l, "sh scripts/gate.sh; true")
	dir := branched(l, bye, "Bye", said)
	out := l.Git("-C", dir, "ls-files")
	for name := range strings.Lines(out) {
		name = strings.TrimSpace(name)
		b, err := os.ReadFile(dir + "/" + name)
		must(t, err)
		if name == "roads.json" || strings.HasPrefix(name, "docs/") || strings.HasPrefix(name, ".changes/") || name == "go.mod" || strings.HasSuffix(name, "go.mod") || strings.HasSuffix(name, "go.sum") {
			continue
		}
		switch filepath.Ext(name) {
		case ".go":
			l.Put(dir+"/"+name, string(b)+"\n// more\n")
		case ".list":
			must(t, os.Remove(dir+"/"+name))
		default:
			l.Put(dir+"/"+name, string(b)+"\n")
		}
	}
	l.Git("-C", dir, "add", "-A")
	l.Git("-C", dir, "commit", "-q", "--amend", "--no-edit")
	d, ps := at(l).Land(Landing{bye, "", time.Minute})
	wants(t, "it is no refusal", ps, Merge+" is not 1")
	const want = "the gates run as the branch has them, and it changes what they are made of: .githooks/pre-commit, .github/workflows/check.yml, .moon/workspace.yml, .prototools, " +
		"cmd/args/main.go, cmd/check/main.go, moon.yml, notes.txt, other.sh, scripts/deep, scripts/deeper, scripts/gate.sh, scripts/limits.list, scripts/more.list, scripts/most.list, sub/args.yml, sub/moon.yml, sub/own.sh, tools/cmd/other/main.go. Read that"
	if s := strings.Join(d.Notes, "\n"); !strings.Contains(s, want) {
		t.Errorf("%s\nwanted\n%s", s, want)
	}

	// what only the branch names decides as well, and one that changes none of it is told nothing
	other := branched(l, "feat/ui/0001-other", "Other", said)
	d, _ = at(l).Land(Landing{"feat/ui/0001-other", "", time.Minute})
	if s := strings.Join(d.Notes, "\n"); strings.Contains(s, "made of") {
		t.Error(s)
	}
	l.Put(other+"/scripts/deeper", "sh scripts/nobodys.list\n")
	l.Put(other+"/scripts/nobodys.list", "2\n")
	l.Git("-C", other, "commit", "-qa", "--amend", "--no-edit")
	d, _ = at(l).Land(Landing{"feat/ui/0001-other", "", time.Minute})
	if s := strings.Join(d.Notes, "\n"); !strings.Contains(s, "made of: scripts/deeper, scripts/nobodys.list. ") {
		t.Error(s)
	}
}

// TestLandWord: without the variable all is done but what others would see, and with it nothing of that is done again.
func TestLandWord(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, ran(l)+"; echo the gate speaks; sleep 0.2")
	was := l.Git("rev-parse", "trunk")
	branched(l, bye, "Bye", said)
	var say strings.Builder
	r := at(l)
	r.Say = &say
	for _, word := range []string{"", "yes", "0"} {
		t.Setenv(Merge, word)
		d, ps := r.Land(Landing{bye, "", time.Minute})
		if wants(t, "no word", ps, Merge+" is not 1 => "+Merge+"=1 before this command alone"); d.Landed || len(d.Gates) != 1 || !d.Gates[0].Done {
			t.Errorf("%+v", d)
		}
		still(l, "no word", was)
		if s := l.Git("-C", l.Origin, "branch"); s != "* trunk" {
			t.Errorf("origin has %q", s)
		}
	}
	first := l.Git("rev-parse", "refs/roads/land/"+bye)
	b, err := os.ReadFile(filepath.Join(l.Dir, ".git", "roads", "land", "feat..ui..0001-say-bye.log"))
	must(t, err)
	if s := say.String(); !strings.Contains(s, "To look on: tail -f "+l.Dir) || !strings.Contains(s, "the gate speaks") || !strings.Contains(s, " so far\n") ||
		strings.Count(s, "== gate: passed before, for this very tree: not run again") != 2 || !strings.Contains(string(b), "not run again") {
		t.Errorf("%s\n---\n%s", s, b)
	}
	d, ps := land(l, bye, "")
	wants(t, "the word", ps)
	over(l, "the word", was, d)
	if s := l.Asked("ran"); s != d.Commit+"\n" || d.Commit != first || !strings.Contains(strings.Join(d.Notes, "\n"), "gate gate was passed before, for this very tree") {
		t.Errorf("%q, %+v", s, d)
	}
}

// TestLandRemembered: what passed on one trunk says nothing of another, though the tree is the same: a gate may ask what differs from trunk.
func TestLandRemembered(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, ran(l))
	branched(l, bye, "Bye", said)
	at(l).Land(Landing{bye, "", time.Minute})
	runs := func(name string, want int) {
		t.Helper()
		if n := strings.Count(l.Asked("ran"), "\n"); n != want {
			t.Errorf("%s: the gate ran %d times, not %d", name, n, want)
		}
	}
	runs("once", 1)
	l.Git("commit", "-q", "--allow-empty", "-m", "chore: other")
	l.Git("push", "-q", "origin", "trunk")
	at(l).Land(Landing{bye, "", time.Minute})
	runs("the same two trees", 1)
	adds(l, l.Dir, "Bye", said) // trunk itself brings one of the two files
	l.Git("rm", "-q", ".changes/Bye.md")
	l.Git("commit", "-q", "--amend", "--no-edit")
	l.Git("push", "-q", "origin", "trunk")
	at(l).Land(Landing{bye, "", time.Minute})
	runs("another trunk", 2)
}

// TestLandGateApart: a gate finds no way from its clone to the repository, by git or by a file in it, and finds trunk where the commit lands.
func TestLandGateApart(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, "set -e; git rev-parse trunk origin/trunk > '"+l.GitHub+"/bases'; git remote > '"+l.GitHub+"/remotes'; echo x >> '"+l.GitHub+"/ran'\n"+
		"if git push -q origin HEAD:trunk || git push -q origin :refs/heads/precious; then exit 1; fi\n"+
		"if grep -rlF lib/.git .git; then exit 2; fi")
	l.Git("branch", "precious")
	branched(l, bye, "Bye", said)
	was := l.Git("rev-parse", "trunk")
	l.Git("commit", "-q", "--allow-empty", "-m", "chore: other")
	base := l.Git("rev-parse", "trunk")
	l.Git("push", "-q", "origin", "trunk")
	l.Git("reset", "-q", "--hard", was) // trunk here is behind origin's
	_, ps := at(l).Land(Landing{bye, "", time.Minute})
	wants(t, "it passes", ps, Merge+" is not 1")
	if s := l.Asked("bases"); s != base+"\n"+base+"\n" {
		t.Errorf("the gate saw trunk at %s, and it lands on %s", s, base)
	}
	if s := l.Asked("remotes"); s != "" {
		t.Errorf("the gate's clone has the remote %s", s)
	}
	l.Git("rev-parse", "refs/heads/precious")
	if s := l.Git("rev-parse", "trunk") + l.Git("-C", l.Origin, "rev-parse", "trunk"); s != was+base {
		t.Errorf("trunk has moved: %s", s)
	}
}

// TestLandForged: a file with the right name is no pass by its name.
func TestLandForged(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, ran(l))
	branched(l, bye, "Bye", said)
	at(l).Land(Landing{bye, "", time.Minute})
	all, _ := filepath.Glob(".git/roads/release/*")
	for _, f := range all {
		l.Put(f, "gate: sh\n")
	}
	at(l).Land(Landing{bye, "", time.Minute})
	if s := l.Asked("ran"); strings.Count(s, "\n") != 2 || len(all) == 0 {
		t.Errorf("%d files; the gate ran on %q", len(all), s)
	}
}

// TestLandChecked: a release that was checked where it was prepared lands without its gates.
func TestLandChecked(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, ran(l))
	p := prepare(l, "")
	t.Chdir(p.Dir)
	check(l, "v0.1.0")
	t.Chdir(l.Dir)
	d, ps := land(l, p.Branch, "")
	wants(t, "land", ps)
	if n := strings.Count(l.Asked("ran"), "\n"); n != 1 || !d.Removed {
		t.Errorf("the gate ran %d times: %+v", n, d)
	}
	_, ps = tag(l, "v0.1.0")
	wants(t, "tag", ps)
}

// TestLandTidy: a branch or a worktree that holds what has not landed stays, and it is told.
func TestLandTidy(t *testing.T) {
	for name, v := range map[string]struct {
		do   func(l *lab.Lab, dir string)
		word string
	}{
		"a commit": {func(l *lab.Lab, dir string) { adds(l, dir, "More", said) }, "it has moved since, to "},
		"ignored": {func(l *lab.Lab, dir string) {
			l.Put(dir+"/.env", "key")
			l.Put(filepath.Join(l.Dir, ".git", "info", "exclude"), ".env\n.bin/\n")
			l.Put(dir+"/.bin/x", "built")
		}, "lies what git does not keep: .env"},
		"a file": {func(l *lab.Lab, dir string) { l.Put(dir+"/new.go", "package lib\n") }, "lies what git does not keep: new.go"},
		"hidden": {func(l *lab.Lab, dir string) {
			l.Git("-C", dir, "update-index", "--assume-unchanged", "lib.go")
			l.Put(dir+"/lib.go", "package lib // more\n")
		}, "lies what git does not keep: lib.go"},
		"locked": {func(l *lab.Lab, dir string) { l.Git("worktree", "lock", dir) }, "is locked"},
		"stands": {func(l *lab.Lab, dir string) {
			l.Put(dir+"/internal/x", "")
			os.Remove(dir + "/internal/x")
			l.Chdir(dir + "/internal")
		}, "this command stands in its worktree"},
	} {
		t.Run(name, func(t *testing.T) {
			l := lab.New(t)
			quick(t)
			gated(l, "true")
			dir := branched(l, bye, "Bye", said)
			tip := l.Git("rev-parse", bye)
			pause = func(at string) {
				if at == "moved" {
					v.do(l, dir)
				}
			}
			d, ps := land(l, bye, "")
			wants(t, name, ps)
			if s := strings.Join(d.Notes, "\n"); !d.Landed || d.Removed || !strings.Contains(s, bye+" stays: ") || !strings.Contains(s, v.word) {
				t.Errorf("%+v", d)
			}
			if _, err := os.Stat(dir + "/Bye.go"); err != nil {
				t.Error(err)
			}
			if !strings.Contains(l.Git("log", "--format=%H", bye), tip) {
				t.Error("the branch is gone")
			}
		})
	}
}

// TestLandUnder: a branch that git is in the middle of something with is no finished one, wherever that is, and what a disk that is away holds nobody
// knows. Neither lands, and neither goes.
func TestLandUnder(t *testing.T) {
	for name, v := range map[string]struct {
		do   func(l *lab.Lab, dir string)
		word string
	}{
		"bisect": {func(l *lab.Lab, dir string) { l.Git("-C", dir, "bisect", "start", "HEAD", "HEAD~2") }, "is in the middle of a bisect in "},
		"rebase": {func(l *lab.Lab, dir string) {
			exec.Command("git", "-C", dir, "rebase", "-q", "--exec", "false", "--force-rebase", "HEAD~1").Run()
		}, "is in the middle of a rebase in "},
		"rebase, by patches": {func(l *lab.Lab, dir string) {
			l.Git("branch", "other", bye+"~1")
			l.Git("-C", dir, "switch", "-q", "other")
			l.Put(dir+"/More.go", "package other\n")
			l.Git("-C", dir, "add", "-A")
			l.Git("-C", dir, "commit", "-qm", "other")
			exec.Command("git", "-C", dir, "rebase", "-q", "--apply", "other", bye).Run()
		}, "is in the middle of a rebase or git am in "},
		"rebase of one above": {func(l *lab.Lab, dir string) {
			l.Git("-C", dir, "switch", "-qc", "above")
			l.Git("-C", dir, "commit", "-q", "--allow-empty", "-m", "above")
			exec.Command("git", "-C", dir, "rebase", "-q", "--update-refs", "--exec", "false", "--force-rebase", "HEAD~2").Run()
		}, "is in the middle of a rebase in "},
		"merge": {func(l *lab.Lab, dir string) {
			l.Git("branch", "other", l.Git("commit-tree", "-p", "trunk", "-m", "x", "trunk^{tree}"))
			l.Git("-C", dir, "merge", "-q", "--no-commit", "--no-ff", "other")
		}, "is in the middle of a merge in "},
		"cherry-pick": {func(l *lab.Lab, dir string) {
			exec.Command("git", "-C", dir, "cherry-pick", l.Git("commit-tree", "-p", "trunk", "-m", "x", "trunk^{tree}")).Run()
		}, "is in the middle of a cherry-pick in "},
		"revert": {func(l *lab.Lab, dir string) {
			l.Git("-C", dir, "revert", "--no-commit", l.Git("commit-tree", "-p", "trunk", "-m", "x", "trunk^{tree}"))
		}, "is in the middle of a revert in "},
		"cherry-pick, between two": {func(l *lab.Lab, dir string) {
			l.Put(l.Git("-C", dir, "rev-parse", "--absolute-git-dir")+"/sequencer/todo", "pick x\n")
		}, "is in the middle of a cherry-pick or a revert in "},
		"locked, away": {func(l *lab.Lab, dir string) {
			l.Git("worktree", "lock", dir)
			must(t, os.Rename(dir, dir+".away"))
		}, "which is not there: what is not committed in it cannot be seen"},
		"away with all": {func(l *lab.Lab, dir string) { must(t, os.Rename(l.Dir+"-wt", l.Dir+"-away")) }, "which is not there: what is not committed in it cannot be seen"},
	} {
		for _, late := range []bool{false, true} { // before all, and between the move and the end
			t.Run(fmt.Sprint(name, " ", late), func(t *testing.T) {
				l := lab.New(t)
				quick(t)
				gated(l, "true")
				alone(l)
				dir := branched(l, bye, "Bye", said)
				adds(l, dir, "More", "feat(ui): more\n\nSpec: 0001")
				tip, was := l.Git("rev-parse", bye), l.Git("rev-parse", "trunk")
				if !late {
					v.do(l, dir)
				}
				pause = func(at string) {
					if at == "moved" {
						v.do(l, dir)
					}
				}
				d, ps := land(l, bye, said)
				if late {
					word, _, _ := strings.Cut(v.word, " in ")
					if name == "locked, away" || name == "away with all" {
						word = "is not there: a disk may be away"
					}
					if s := strings.Join(d.Notes, "\n"); !d.Landed || d.Removed || !strings.Contains(s, bye+" stays: ") || !strings.Contains(s, strings.TrimPrefix(word, "is ")) {
						t.Errorf("%s: %+v %s", name, d, words(ps))
					}
				} else if wants(t, name, ps, append([]string{v.word}, map[string][]string{"merge": nil}[name]...)...); d.Landed || l.Git("rev-parse", "trunk") != was {
					t.Errorf("%s: %+v", name, d)
				}
				if s := l.Git("rev-parse", "refs/heads/"+bye); s != tip {
					t.Errorf("%s: the branch is at %s", name, s)
				}
			})
		}
	}
	// a directory that was only deleted holds nothing
	l := lab.New(t)
	quick(t)
	gated(l, "true")
	was := l.Git("rev-parse", "trunk")
	must(t, os.RemoveAll(branched(l, bye, "Bye", said)))
	branched(l, "feat/ui/0001-other", "Other", said)
	d, ps := land(l, bye, "")
	if wants(t, "deleted", ps); d.Commit != l.Git("rev-parse", "trunk") || d.Commit == was || !d.Removed {
		t.Errorf("%+v", d)
	}
	// trunk's own checkout is away
	l.Git("switch", "-qc", "chore/ui/xxx-main")
	l.Git("worktree", "add", "-q", l.Dir+"-wt/trunk", "trunk")
	l.Git("worktree", "lock", l.Dir+"-wt/trunk")
	must(t, os.Rename(l.Dir+"-wt/trunk", l.Dir+"-wt/away"))
	_, ps = land(l, "feat/ui/0001-other", "")
	wants(t, "trunk's away", ps, "trunk is checked out in "+l.Dir+"-wt/trunk, which is not there")
}

// TestLandMerged: what a branch changes in a merge alone is seen, and it is not called empty.
func TestLandMerged(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, "true")
	alone(l)
	dir := l.Dir + "-wt/x"
	l.Git("worktree", "add", "-q", "-b", bye, dir, "trunk")
	l.Git("commit", "-q", "--allow-empty", "-m", "chore: other")
	was := l.Git("rev-parse", "trunk")
	l.Git("-C", dir, "merge", "-q", "--no-ff", "--no-commit", "trunk")
	l.Put(dir+"/Bye.go", "package lib\n\n// Bye is said.\nconst Bye = 1\n")
	l.Put(dir+"/.changes/Bye.md", "---\nkind: added\n---\n\nBye.\n")
	l.Git("-C", dir, "add", "-A")
	l.Git("-C", dir, "commit", "-q", "-m", "Merge trunk, and a thing done in it")
	_, ps := land(l, bye, "")
	wants(t, "a merge", ps, "what "+bye+" changes is in a merge alone, and no commit says what it is => make a commit of it, where the branch is checked out: git reset --soft "+was[:12]+", and git commit")
	l.Git("-C", dir, "reset", "-q", "--soft", was[:12])
	l.Git("-C", dir, "commit", "-qm", said)
	d, ps := land(l, bye, "")
	wants(t, "as it says", ps)
	over(l, "as it says", was, d)
}

// TestLandAbove: a branch built on another lands without what that one brought, also where both changed the same lines since.
func TestLandAbove(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, "true")
	branched(l, bye, "Bye", said)
	const more = "feat/ui/0001-say-more"
	up := l.Dir + "-wt/up"
	l.Git("worktree", "add", "-q", "-b", more, up, bye)
	l.Put(up+"/Bye.go", "package lib\n\n// Bye is said.\nconst Bye = 2\n")
	adds(l, up, "More", "feat(ui): say more\n\nSpec: 0002")
	tip := l.Git("rev-parse", bye)
	l.Put("lib.go", "package lib\n") // on another trunk: else one commit within a second is the squash itself, to the byte
	l.Commit("chore: x")
	l.Git("push", "-q", l.Origin, "trunk", bye)
	l.Git("tag", more, "trunk") // git's short name of the branch is another then
	l.Put(".git/roads/landed", "0123 a line that a kill has cut")
	d, ps := land(l, bye, "")
	wants(t, "the lower", ps)
	s := strings.Join(d.Notes, "\n")
	if !strings.Contains("\n"+s, "\n"+more+" was built on it. Where it is checked out: git rebase --onto trunk "+tip[:12]) || !strings.Contains(s, "origin still has the branch: git push origin --delete "+bye) || !d.Removed {
		t.Error(s)
	}
	d, ps = land(l, more, "")
	wants(t, "the upper", ps)
	if s := l.Git("log", "-1", "--format=%B", "trunk"); s != "feat(ui): say more\n\nSpec: 0002" || l.Git("show", "trunk:Bye.go") == "" || !strings.Contains(l.Git("show", "trunk:Bye.go"), "= 2") {
		t.Errorf("%s\n%+v", s, d)
	}
	if s := l.Git("show", "trunk:lib.go"); s != "package lib" { // which neither branch has
		t.Errorf("trunk's own change is gone:\n%s", s)
	}
}

// TestLandAgain: what has landed and was taken back is not on trunk, whatever its history says: neither it nor what is built on it is taken for
// landed, and nothing is deleted.
func TestLandAgain(t *testing.T) {
	const again = "feat/ui/0001-again"
	for _, origin := range []bool{false, true} {
		for _, how := range []string{"taken back", "changed since", "a driver that keeps trunk's"} {
			for _, more := range []bool{false, true} {
				if origin && how != "taken back" {
					continue
				}
				l := lab.New(t)
				quick(t)
				gated(l, "true")
				if !origin {
					alone(l)
				}
				name := fmt.Sprint(how, " ", origin, " ", more)
				branched(l, bye, "Bye", said)
				tip := l.Git("rev-parse", bye)
				first, ps := land(l, bye, "")
				wants(t, name, ps)
				l.Put("else.go", "package lib\n")
				l.Commit("chore: else")
				if how == "taken back" {
					l.Git("revert", "--no-edit", first.Commit)
				} else {
					if how != "changed since" {
						l.Git("config", "merge.ours.driver", "true")
						l.Put(".gitattributes", "*.go merge=ours\n")
					}
					l.Put("Bye.go", "package lib\n\n// Bye is no longer said.\nconst Bye = 0\n")
					l.Commit("chore: other")
				}
				if origin {
					l.Git("push", "-q", "origin", "trunk")
				}
				branch, dir := bye, l.Dir+"-wt/again"
				if more {
					branch = again
				}
				l.Git("worktree", "add", "-q", "-b", branch, dir, tip)
				if more {
					adds(l, dir, "Mend", "feat(ui): mend it\n\nSpec: 0001")
				}
				was := l.Git("rev-parse", "trunk")
				d, ps := land(l, branch, "")
				if wants(t, name, ps, first.Commit[:12]+", and trunk has not all of that now: it was taken back, or changed since"); d.Landed || d.Removed || l.Git("rev-parse", "trunk") != was {
					t.Errorf("%s: %+v", name, d)
				}
				if s := words(ps); !strings.Contains(s, "to land it again: git rebase --onto trunk "+l.Git("rev-parse", first.Commit+"~1")[:12]) || more != strings.Contains(s, "to land without it: git rebase --onto trunk "+tip[:12]) || more == strings.Contains(s, "git branch -D "+bye) {
					t.Errorf("%s: %s", name, s)
				}
				l.Git("rev-parse", "refs/heads/"+branch)
				if how != "taken back" {
					continue
				}
				from, file := first.Commit+"~1", "Bye.go"
				if more && origin {
					from, file = tip, "Mend.go"
				}
				l.Git("-C", dir, "rebase", "-q", "--onto", "trunk", from)
				message := ""
				if more && !origin {
					message = said + "\n"
				}
				d, ps = land(l, branch, message)
				wants(t, name+", as it says", ps)
				over(l, name, was, d)
				if _, err := os.Stat(file); err != nil {
					t.Errorf("%s: %v", name, err)
				}
				if _, err := os.Stat("Bye.go"); (err == nil) != (file == "Bye.go") {
					t.Errorf("%s: Bye.go: %v", name, err)
				}
			}
		}
	}
}

// TestLandAgainSame: one commit that lands in the second it was made in is the very same on trunk. What is built on it is no less told that it was
// taken back. TestLandAgain comes to that by chance alone.
func TestLandAgainSame(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, "true")
	alone(l)
	branched(l, bye, "Bye", said)
	tip := l.Git("rev-parse", bye)
	l.Git("merge", "-q", "--ff-only", bye)
	l.Put(".git/roads/landed", "\n"+tip+" "+tip+" "+bye+"\n")
	l.Git("revert", "--no-edit", tip)
	const again = "feat/ui/0001-again"
	dir := l.Dir + "-wt/again"
	l.Git("worktree", "add", "-q", "-b", again, dir, tip)
	adds(l, dir, "Mend", "feat(ui): mend it\n\nSpec: 0001")
	was := l.Git("rev-parse", "trunk")
	d, ps := land(l, again, "")
	if wants(t, "the same commit", ps, tip[:12]+", and trunk has not all of that now: it was taken back, or changed since"); d.Landed || l.Git("rev-parse", "trunk") != was {
		t.Errorf("%+v", d)
	}
	if s := words(ps); !strings.Contains(s, "to land it again: git rebase --onto trunk "+l.Git("rev-parse", tip+"~1")[:12]) {
		t.Error(s)
	}
}

// TestLandQuoted: a command that is told is one that a shell takes as it is meant.
func TestLandQuoted(t *testing.T) {
	words := []string{"a", "a b", "it's", "$(touch x);y", "", "-a", "é", "a\nb", "`x`", "*", "~", "#a", "a/b.c-d_e@f:g=h+i%j,k"}
	if runtime.GOOS != "windows" { // it may have no sh, and the lab below says so
		out, err := exec.Command("sh", "-c", "printf '%s|' "+quoted(words...)).Output()
		if string(out) != strings.Join(words, "|")+"|" || err != nil {
			t.Errorf("%q, %v", out, err)
		}
	}
	if s := quoted("feat/ui/0001-x", "/a/b.go"); s != "feat/ui/0001-x /a/b.go" {
		t.Error(s)
	}
	if s := quoted("=ls"); s != "'=ls'" { // zsh would put a program's place there
		t.Error(s)
	}
	const odd, as = "feat/ui/0001-$(x);y", "'feat/ui/0001-$(x);y'"
	l := lab.New(t)
	quick(t)
	gated(l, "true")
	l.Git("branch", odd, "trunk")
	_, ps := land(l, odd, "")
	wants(t, "nothing", ps, "git branch -D "+as+",")
	l.Git("branch", "-D", odd)
	l.Git("switch", "-qc", odd)
	adds(l, l.Dir, "Bye", "say bye")
	l.Git("push", "-q", "origin", odd)
	_, ps = land(l, "", "")
	wants(t, "no message", ps, "roads land "+as+" --message <file> takes another")
	adds(l, l.Dir, "More", said)
	d, ps := land(l, "", "")
	wants(t, "a draft", ps, "roads land "+as+" --message '"+d.Draft+"'")
	d, ps = land(l, "", said)
	wants(t, "land", ps)
	if s := strings.Join(d.Notes, "\n"); !strings.Contains(s, "git switch trunk && git branch -D "+as) {
		t.Error(s)
	}
	l.Git("switch", "-q", "trunk")
	d, ps = land(l, odd, "")
	wants(t, "away", ps)
	if s := strings.Join(d.Notes, "\n"); !strings.Contains(s, "git push origin --delete "+as) {
		t.Error(s)
	}
	dir := branched(l, odd, "It's", said)
	pause = func(at string) {
		if at == "moved" {
			l.Chdir(dir)
		}
	}
	d, ps = land(l, odd, "")
	wants(t, "stands", ps)
	if s := strings.Join(d.Notes, "\n"); !strings.Contains(s, "worktree remove "+quoted(dir)+" && ") || !strings.Contains(s, " "+as) {
		t.Error(s)
	}
}

// TestLandLast: what changes after the last question, when git itself begins to move, or this clone's settings would have it do otherwise. git's own
// conditions hold then.
func TestLandLast(t *testing.T) {
	quick(t)
	const merges, moves = "*' merge -q --ff-only'*|*' merge -q --no-squash'*", "*'update-ref -m roads land'*"
	path := ""
	begun := func(checkedOut bool) (l *lab.Lab, dir, was string) {
		l = lab.New(t)
		path = os.Getenv("PATH")
		gated(l, "true")
		alone(l)
		dir = branched(l, bye, "Bye", said)
		was = l.Git("rev-parse", "trunk")
		if !checkedOut {
			l.Git("switch", "-qc", "chore/ui/xxx-main")
		}
		return l, dir, was
	}
	other := func(l *lab.Lab, was string) string {
		return l.Git("commit-tree", "-p", was, "-m", "other", was+"^{tree}")
	}
	stands := func(l *lab.Lab, name, at string, d Landed) {
		t.Helper()
		if now := l.Git("rev-parse", "refs/heads/trunk"); now != at || d.Landed || l.Git("branch", "--list", bye) == "" {
			t.Errorf("%s: trunk is %s, not %s: %+v", name, now, at, d)
		}
	}

	for _, checkedOut := range []bool{true, false} {
		l, _, was := begun(checkedOut)
		theirs := other(l, was)
		wrap(l, "git", "case \"$*\" in "+merges+"|"+moves+") \"$real\" update-ref refs/heads/trunk "+theirs+";; esac")
		d, ps := land(l, bye, "")
		t.Setenv("PATH", path)
		wants(t, "trunk moves", ps, "trunk has not moved here")
		stands(l, "trunk moves", theirs, d)

		// the hooks of this clone may say no
		l, _, was = begun(checkedOut)
		hook := filepath.Join(l.Dir, ".git", "hooks", "reference-transaction")
		l.Put(hook, "#!/bin/sh\n[ \"$1\" = prepared ] || exit 0\n! grep -q ' refs/heads/trunk$'\n")
		must(t, os.Chmod(hook, 0o755))
		d, ps = land(l, bye, "")
		wants(t, "a hook says no", ps, "trunk has not moved here")
		stands(l, "a hook says no", was, d)
	}

	l, _, was := begun(true) // a file that git ignores comes last
	l.GitHubSays("ignored", "Bye.go\n")
	l.Git("config", "core.excludesFile", filepath.Join(l.GitHub, "ignored"))
	wrap(l, "git", "case \"$*\" in "+merges+") echo mine > Bye.go;; esac")
	d, ps := land(l, bye, "")
	t.Setenv("PATH", path)
	wants(t, "an ignored file", ps, "trunk has not moved here")
	stands(l, "an ignored file", was, d)
	if b, err := os.ReadFile("Bye.go"); err != nil || string(b) != "mine\n" {
		t.Errorf("it is written over: %q %v", b, err)
	}

	l, _, was = begun(true) // settings that make another merge of it, and work beside it
	l.Git("config", "branch.trunk.mergeOptions", "--squash")
	l.Git("config", "merge.autostash", "true")
	l.Put("beside.go", "package lib\n")
	l.Git("add", "beside.go")
	l.Put("beside.go", "package lib // more\n")
	d, ps = land(l, bye, "")
	wants(t, "settings", ps)
	if s := l.Git("status", "--porcelain"); s != "AM beside.go" || l.Git("rev-parse", "trunk") != d.Commit || l.Git("rev-parse", "trunk^") != was {
		t.Errorf("settings: %q %+v", s, d)
	}

	l, _, _ = begun(true) // the branch gets a commit as it is taken away
	theirs := other(l, l.Git("rev-parse", bye))
	wrap(l, "git", "case \"$*\" in *'update-ref -d refs/heads/'*) \"$real\" update-ref refs/heads/"+bye+" "+theirs+";; esac")
	d, ps = land(l, bye, "")
	t.Setenv("PATH", path)
	wants(t, "the branch moves", ps)
	if s := l.Git("rev-parse", "refs/heads/"+bye); s != theirs || d.Removed || !strings.Contains(strings.Join(d.Notes, "\n"), bye+" stays: git update-ref") {
		t.Errorf("the branch moves: it is at %s: %+v", s, d)
	}

	// with an origin: a fetch asks no hook, and a file in the way once origin has moved is named
	l = lab.New(t)
	path = os.Getenv("PATH")
	gated(l, "true")
	branched(l, bye, "Bye", said)
	was = l.Git("rev-parse", "trunk")
	next := other(l, was)
	l.Git("push", "-q", l.Origin, next+":refs/heads/trunk")
	l.Git("update-ref", "-d", "refs/remotes/origin/trunk")
	hook := filepath.Join(l.Dir, ".git", "hooks", "reference-transaction")
	l.Put(hook, "#!/bin/sh\nif grep -q ' refs/remotes/origin/trunk$'; then touch '"+l.GitHub+"/hooked'; fi\n")
	must(t, os.Chmod(hook, 0o755))
	pause = func(at string) {
		if at == "sent" {
			l.Put("Bye.go", "package mine\n")
		}
	}
	wrap(l, "git", "case \"$*\" in *fetch*) \"$real\" \"$@\"; code=$?; if [ -e '"+l.GitHub+"/hooked' ]; then mv '"+l.GitHub+"/hooked' '"+l.GitHub+"/fetched'; fi; exit $code;; esac")
	d, ps = land(l, bye, "")
	t.Setenv("PATH", path)
	wants(t, "a file in the way", ps, "has of its own what this would write over: Bye.go")
	if _, err := os.Stat(filepath.Join(l.GitHub, "fetched")); err == nil || d.Landed {
		t.Errorf("a hook ran at the fetch: %v %+v", err, d)
	}
	pause = func(string) {}
	must(t, os.Remove("Bye.go"))
	d, ps = land(l, bye, "")
	wants(t, "again", ps)
	over(l, "again", next, d)
}

// TestLandNever: a lower branch that was noted, and that trunk never got, lands with the one above it. What is noted in no order is read in the
// branches' own.
func TestLandNever(t *testing.T) {
	const more, most = "feat/ui/0001-say-more", "feat/ui/0001-say-most"
	l := lab.New(t)
	quick(t)
	gated(l, "true")
	alone(l)
	was := l.Git("rev-parse", "trunk")
	branched(l, bye, "Bye", said)
	up := l.Dir + "-wt/up"
	l.Git("worktree", "add", "-q", "-b", more, up, bye)
	adds(l, up, "More", "feat(ui): say more\n\nSpec: 0001")
	pause = func(at string) {
		if at == "noted" {
			l.Put("Bye.go", "package mine\n")
		}
	}
	_, ps := land(l, bye, "")
	wants(t, "noted alone", ps, "write over: Bye.go")
	must(t, os.Remove("Bye.go"))
	pause = func(string) {}
	d, ps := land(l, more, said)
	wants(t, "the upper", ps)
	if s := l.Git("diff", "--name-only", was, "trunk", "--", "*.go"); s != "Bye.go\nMore.go" || !d.Landed {
		t.Errorf("landed: %s\n%+v", s, d)
	}

	// three on each other: the last without what both brought, though the lowest was noted last
	l = lab.New(t)
	quick(t)
	gated(l, "true")
	alone(l)
	branched(l, bye, "Bye", said)
	l.Git("worktree", "add", "-q", "-b", more, l.Dir+"-wt/up", bye)
	adds(l, l.Dir+"-wt/up", "More", "feat(ui): say more\n\nSpec: 0001")
	l.Git("worktree", "add", "-q", "-b", most, l.Dir+"-wt/most", more)
	adds(l, l.Dir+"-wt/most", "Most", "feat(ui): say most\n\nSpec: 0001")
	l.Git("commit", "-q", "--allow-empty", "-m", "chore: other") // else the one commit is the squash, to the byte
	for _, b := range []string{bye, more} {
		_, ps = land(l, b, "")
		wants(t, b, ps)
	}
	b, err := os.ReadFile(".git/roads/landed")
	must(t, err)
	l.Put(".git/roads/landed", string(b)+strings.SplitAfter(string(b), "\n")[1])
	d, ps = land(l, most, "")
	wants(t, "the last", ps)
	if d.Message != "feat(ui): say most\n\nSpec: 0001\n" {
		t.Errorf("%q", d.Message)
	}

	// what trunk made of the lower one since is in the upper one, which was brought up to date by a merge
	l = lab.New(t)
	quick(t)
	gated(l, "true")
	alone(l)
	branched(l, bye, "Bye", said)
	up = l.Dir + "-wt/up"
	l.Git("worktree", "add", "-q", "-b", most, up, bye)
	l.Git("commit", "-q", "--allow-empty", "-m", "chore: other")
	_, ps = land(l, bye, "")
	wants(t, "the lower", ps)
	l.Put("Bye.go", "package lib\n\n// Bye is said otherwise.\nconst Bye = 3\n")
	l.Commit("chore: otherwise")
	l.Git("-C", up, "merge", "-q", "--no-edit", "-X", "theirs", "trunk")
	adds(l, up, "Most", "feat(ui): say most\n\nSpec: 0001")
	d, ps = land(l, most, "feat(ui): say most\n\nSpec: 0001\n")
	wants(t, "merged since", ps)
	if s := l.Git("show", "trunk:Bye.go"); !strings.Contains(s, "= 3") || !d.Landed {
		t.Errorf("%s\n%+v", s, d)
	}
}

// TestLandWhose: whose the commit is, and when it was made, by dates that are said here; and which of the branch's commits it is made of.
func TestLandWhose(t *testing.T) {
	const us, ann, signer = "lib <" + lab.Mail + ">", "Ann <ann@example.org>", "Sig <Sig@example.com>"
	type one struct{ who, when, message string }
	for name, v := range map[string]struct {
		steps     []one
		who, when string
		credits   int
	}{
		"ours":               {[]one{{"Old <" + lab.Mail + ">", "1000000000 +0100", "fix(ui): a"}, {us, "1100000000 +0200", "fix(ui): b"}}, us, "1100000000 +0200", 0},
		"theirs, mended":     {[]one{{ann, "1000000000 +0100", "fix(ui): a"}, {us, "1100000000 +0200", "fix(ui): b"}}, ann, "1100000000 +0200", 0},
		"a signer's":         {[]one{{us, "1000000000 +0100", "fix(ui): a"}, {signer, "1100000000 +0200", "fix(ui): b"}}, signer, "1100000000 +0200", 0},
		"theirs, a signer's": {[]one{{signer, "1000000000 +0100", "fix(ui): a"}, {ann, "900000000 +0000", "fix(ui): b"}}, ann, "900000000 +0000", 0},
	} {
		l := lab.New(t)
		quick(t)
		gated(l, "true")
		alone(l)
		l.Put("docs/release-signers", "# who\nx@example.com,SIG@example.com ssh-ed25519 AAAA\n"+l.Git("show", "trunk:docs/release-signers")+"\n")
		l.Commit("chore: signers")
		was := l.Git("rev-parse", "trunk")
		dir := branched(l, bye, "Bye", "x")
		l.Git("-C", dir, "reset", "-q", "--soft", "trunk")
		for i, s := range v.steps {
			l.Setenv("GIT_AUTHOR_DATE", s.when)
			l.Put(dir+"/x"+strconv.Itoa(i), "x")
			l.Git("-C", dir, "add", "-A")
			l.Git("-C", dir, "commit", "-q", "--author="+s.who, "-m", s.message)
		}
		if name == "theirs, mended" { // who is ours is said by trunk, not by the branch
			l.Put(dir+"/docs/release-signers", "ann@example.org ssh-ed25519 AAAA\n"+l.Git("show", "trunk:docs/release-signers")+"\n")
			l.Git("-C", dir, "commit", "-qa", "--amend", "--no-edit")
		}
		os.Unsetenv("GIT_AUTHOR_DATE")
		r := at(l)
		r.Root = dir
		l.Setenv("GIT_COMMITTER_DATE", "1000000001 +0000") // of whoever has set it, for something else
		l.Setenv(Merge, "1")
		d, ps := r.Land(Landing{bye, "fix(ui): both\n\nWhy.\n", time.Minute})
		os.Unsetenv("GIT_COMMITTER_DATE")
		wants(t, name, ps)
		if s := l.Git("log", "-1", "--date=raw", "--format=%an <%ae>|%ad|%B", "trunk"); s != v.who+"|"+v.when+"|fix(ui): both\n\nWhy." || l.Git("rev-parse", "trunk^") != was {
			t.Errorf("%s: %s\n%+v", name, s, d)
		}
		if s := l.Git("log", "-1", "--format=%ct", "trunk"); s == "1000000001" {
			t.Errorf("%s: it was made in 2001", name)
		}
	}

	// commits of two lines, by the clock one after the other, are told line by line
	l := lab.New(t)
	quick(t)
	gated(l, "true")
	alone(l)
	dir := l.Dir + "-wt/x"
	l.Git("worktree", "add", "-q", "-b", bye, dir, "trunk")
	step := func(when int, name string) {
		l.Setenv("GIT_COMMITTER_DATE", strconv.Itoa(2000000000+when)+" +0000")
		l.Put(dir+"/"+name, name)
		l.Git("-C", dir, "add", "-A")
		l.Git("-C", dir, "commit", "-qm", "fix(ui): "+name)
	}
	step(1, "a1")
	l.Git("-C", dir, "switch", "-qc", "side")
	step(2, "b1")
	l.Git("-C", dir, "switch", "-q", bye)
	step(3, "a2")
	l.Git("-C", dir, "switch", "-q", "side")
	step(4, "b2")
	l.Git("-C", dir, "switch", "-q", bye)
	step(5, "a3")
	l.Git("-C", dir, "merge", "-q", "--no-edit", "side")
	os.Unsetenv("GIT_COMMITTER_DATE")
	d, _ := land(l, bye, "")
	if s := strings.Join(strings.Fields(strings.ReplaceAll(d.Message, "fix(ui): ", "")), " "); s != "a1 a2 a3 b1 b2" && s != "a1 b1 b2 a2 a3" {
		t.Errorf("told as %s", s)
	}

	// trunk and the branch have each merged the other: what trunk has of it is no part of what lands
	l = lab.New(t)
	quick(t)
	gated(l, "true")
	alone(l)
	dir = branched(l, bye, "Bye", said)
	first := l.Git("rev-parse", bye)
	l.Git("commit", "-q", "--allow-empty", "-m", "chore: other")
	theirs := l.Git("rev-parse", "trunk")
	l.Git("merge", "-q", "--no-ff", "--no-edit", first)
	l.Git("-C", dir, "merge", "-q", "--no-edit", theirs)
	adds(l, dir, "More", "feat(ui): more\n\nSpec: 0001")
	d, ps := land(l, bye, "")
	wants(t, "each other", ps)
	if d.Message != "feat(ui): more\n\nSpec: 0001\n" {
		t.Errorf("%q", d.Message)
	}
}

// TestLandDriver: a merge driver is a setting of one machine, and may keep one side alone. It has no say in what lands, nor in whether it has; what
// trunk's .gitattributes says of git's own ways has.
func TestLandDriver(t *testing.T) {
	for _, driver := range []string{"true", "exit 1", "exit 129", "cp %B %A"} {
		l := lab.New(t)
		quick(t)
		l.Put(".gitattributes", "m.txt merge=x\n")
		l.Put("m.txt", "1\n")
		l.Put("n\u00e9 1.txt", "1\n")
		gated(l, ran(l))
		alone(l)
		dir := branched(l, bye, "Bye", said)
		l.Put(dir+"/m.txt", "2\n")
		l.Put(dir+"/n\u00e9 1.txt", "2\n")
		l.Git("-C", dir, "commit", "-qa", "--amend", "--no-edit")
		l.Put("m.txt", "3\n")
		l.Put("n\u00e9 1.txt", "3\n")
		l.Commit("chore: x")
		l.Git("config", "merge.x.driver", driver)
		d, ps := land(l, bye, "")
		if wants(t, driver, ps, bye+" and trunk have changed the same lines: m.txt, n\u00e9 1.txt =>"); d.Landed || l.Asked("ran") != "" {
			t.Errorf("%s: %+v", driver, d)
		}
	}
	l := lab.New(t)
	quick(t)
	l.Put(".gitattributes", "m.txt merge=union\n")
	l.Put("m.txt", "1\n")
	gated(l, "true")
	alone(l)
	dir := branched(l, bye, "Bye", said)
	l.Put(dir+"/m.txt", "1\n2\n")
	l.Git("-C", dir, "commit", "-qa", "--amend", "--no-edit")
	l.Put("m.txt", "1\n3\n")
	l.Commit("chore: x")
	l.Git("switch", "-q", "--detach", "HEAD~2") // what is checked out says nothing
	_, ps := land(l, bye, "")
	wants(t, "union", ps)
	if s := l.Git("show", "trunk:m.txt"); s != "1\n3\n2" {
		t.Errorf("%q", s)
	}
}

// TestLandShallow: a clone that is cut off lands as any other.
func TestLandShallow(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, "true")
	dir := branched(l, bye, "Bye", said)
	l.Setenv("GIT_COMMITTER_DATE", "1000000001 +0000")
	l.Git("-C", dir, "commit", "-q", "--amend", "--no-edit") // what lands is another commit then, that no branch has yet
	os.Unsetenv("GIT_COMMITTER_DATE")
	was := l.Git("rev-parse", "trunk")
	before := l.Git("rev-parse", "trunk^")
	l.Put(".git/shallow", was+"\n")
	l.Git("reflog", "expire", "--expire=now", "--all")
	l.Git("prune", "--expire=now")
	if err := exec.Command("git", "cat-file", "-e", before).Run(); err == nil {
		t.Fatal("what was cut off is still there")
	}
	if s := l.Git("rev-list", "--count", "trunk"); s != "1" {
		t.Fatalf("%s commits", s)
	}
	d, ps := land(l, bye, "")
	wants(t, "land", ps)
	over(l, "land", was, d)
}

// TestLandLinks: a link is what lands, and not what it leads to; and a directory that becomes one holds nothing of trunk's checkout alone.
func TestLandLinks(t *testing.T) {
	l := lab.New(t)
	quick(t)
	l.Put("d/x", "1\n")
	gated(l, ran(l))
	alone(l)
	dir := branched(l, bye, "Bye", said)
	must(t, os.RemoveAll(dir+"/d"))
	must(t, os.Symlink("examples", dir+"/d"))
	must(t, os.Symlink("/nowhere/at-all", dir+"/out"))
	l.Git("-C", dir, "add", "-A")
	l.Git("-C", dir, "commit", "-q", "--amend", "--no-edit")
	was := l.Git("rev-parse", "trunk")
	l.Put("d/z", "mine\n")
	_, ps := land(l, bye, "")
	wants(t, "in the way", ps, "has of its own what this would write over: d/z =>")
	if b, err := os.ReadFile("d/z"); err != nil || string(b) != "mine\n" || l.Asked("ran") != "" {
		t.Errorf("%q %v", b, err)
	}
	must(t, os.Remove("d/z"))
	d, ps := land(l, bye, "")
	wants(t, "land", ps)
	over(l, "land", was, d)
	for name, want := range map[string]string{"d": "examples", "out": "/nowhere/at-all"} {
		if to, err := os.Readlink(name); to != want {
			t.Errorf("%s: %q %v", name, to, err)
		}
	}
}

// TestLandSubmodule: which commit of another repository trunk is built with lands as any file does; what lies in its checkout is nobody's to touch.
func TestLandSubmodule(t *testing.T) {
	l := lab.New(t)
	quick(t)
	l.Git("config", "--global", "protocol.file.allow", "always")
	sub := l.Dir + "-sub"
	l.Git("init", "-q", sub)
	l.Put(sub+"/a", "1\n")
	l.Git("-C", sub, "add", "-A")
	l.Git("-C", sub, "commit", "-qm", "1")
	l.Git("submodule", "add", "-q", sub, "sub")
	l.Commit("chore: sub")
	gated(l, "true")
	alone(l)
	dir := branched(l, bye, "Bye", said)
	l.Put(sub+"/a", "2\n")
	l.Git("-C", sub, "commit", "-qam", "2")
	two := l.Git("-C", sub, "rev-parse", "HEAD")
	l.Git("-C", dir, "submodule", "update", "-q", "--init")
	l.Git("-C", dir+"/sub", "fetch", "-q")
	l.Git("-C", dir+"/sub", "checkout", "-qb", "mine")
	l.Git("-C", dir+"/sub", "commit", "-q", "--allow-empty", "-m", "here alone")
	l.Git("-C", dir, "add", "sub")
	l.Git("-C", dir, "commit", "-q", "--amend", "--no-edit")
	l.Git("config", "submodule.sub.ignore", "all")
	d, ps := land(l, bye, "")
	wants(t, "a commit that nobody can fetch", ps, "the submodule sub is to be at "+l.Git("-C", dir, "rev-parse", "HEAD:sub")[:12]+", and no branch of its remote and no tag has that")
	l.Git("-C", dir+"/sub", "checkout", "-q", two)
	l.Git("-C", dir, "add", "sub")
	l.Git("-C", dir, "commit", "-q", "--amend", "--no-edit")
	l.Put(dir+"/sub/a", "work\n")
	_, ps = land(l, bye, "")
	wants(t, "work in the branch's", ps, dir+" has what is not committed, and would not land:\n M sub")
	l.Git("-C", dir+"/sub", "checkout", "-q", "a")
	l.Put("sub/a", "work\n")
	_, ps = land(l, bye, "")
	wants(t, "work in trunk's", ps, "has of its own what this would write over: sub")
	l.Git("-C", "sub", "checkout", "-q", "a")
	d, ps = land(l, bye, "")
	wants(t, "land", ps)
	if s := l.Git("rev-parse", "trunk:sub"); s != two || !d.Landed || d.Removed || strings.Contains(strings.Join(d.Notes, "\n"), "is not known") || !strings.Contains(strings.Join(d.Notes, "\n"), "containing submodules") {
		t.Errorf("%s %+v", s, d)
	}
	if b, err := os.ReadFile("sub/a"); err != nil || string(b) != "1\n" {
		t.Errorf("%q %v", b, err)
	}
}

// TestLandOverlooked: a file that is gone, and of which git was told not to say so, is work as well; but a sparse checkout has no such file.
func TestLandOverlooked(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, "true")
	was := l.Git("rev-parse", "trunk")
	dir := branched(l, bye, "Bye", said)
	l.Git("-C", dir, "update-index", "--assume-unchanged", "lib.go")
	must(t, os.Remove(dir+"/lib.go"))
	_, ps := land(l, bye, "")
	wants(t, "gone", ps, "told to overlook what has changed: lib.go")
	l.Git("-C", dir, "update-index", "--no-assume-unchanged", "lib.go")
	l.Git("-C", dir, "checkout", "-q", "lib.go")
	l.Git("-C", dir, "update-index", "--assume-unchanged", "lib.go")
	must(t, os.Chmod(dir+"/lib.go", 0o755))
	_, ps = land(l, bye, "")
	wants(t, "may be run", ps, "told to overlook what has changed: lib.go")
	l.Git("-C", dir, "update-index", "--no-assume-unchanged", "lib.go")
	must(t, os.Remove(dir+"/lib.go"))
	l.Git("-C", dir, "update-index", "--skip-worktree", "lib.go")
	d, ps := land(l, bye, "")
	wants(t, "sparse", ps)
	over(l, "sparse", was, d)
}

// TestLandUnswept: where what a gate leaves cannot be taken away, the next one would find it: that is no pass.
func TestLandUnswept(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, "true")
	was := l.Git("rev-parse", "trunk")
	branched(l, bye, "Bye", said)
	wrap(l, "git", "case \"$*\" in 'clean '*) echo cannot be swept >&2; exit 1;; esac")
	_, ps := land(l, bye, "")
	wants(t, "not swept", ps, "cannot be swept")
	still(l, "not swept", was)
}

// TestLandTimes: how often is asked, and how long is waited, where no test says otherwise.
func TestLandTimes(t *testing.T) {
	for name, v := range map[string][3]time.Duration{"beat": {beat, 10 * time.Second, time.Minute}, "poll": {poll, 10 * time.Second, time.Minute}, "queue": {queue, time.Minute, time.Hour}, "start": {start, time.Minute, 5 * time.Minute}, "settle": {settle, time.Second, 10 * time.Second}} {
		if v[0] < v[1] || v[0] > v[2] {
			t.Errorf("%s: %s", name, v[0])
		}
	}
}

// TestLandWords: what the one commit says, and whose it is.
func TestLandWords(t *testing.T) {
	type one struct{ who, message string }
	const us, ann, bob = "lib <" + lab.Mail + ">", "Ann <ann@example.org>", "Bob <bob@example.org>"
	for name, v := range map[string]struct {
		steps []one
		given string
		want  string // the message, or the draft
		who   string
		wrong []string
	}{
		"one": {steps: []one{{us, "fix(ui): x\n\nWhy.\n\nSpec: 005"}}, want: "fix(ui): x\n\nWhy.\n\nSpec: 005\n", who: us},
		"several": {steps: []one{{us, "test(ui): a test\n\nIt fails.\n\nSpec: 005\nBench: 2 ns -> 1 ns"}, {us, "feat(ui): x\n\nWhy.\n\nAnd why.\n\nSpec: 0005\nFixes: #7"}, {us, "fixup! feat(ui): x\n\nRefs: #7\nRefs: #8"}},
			want:  "feat(ui): x\n\nWhy.\n\nAnd why.\n\ntest(ui): a test\n\nIt fails.\n\nSpec: 0005\nBench: 2 ns -> 1 ns\nFixes: #7\nRefs: #8\n",
			wrong: []string{"3 commits become one"}},
		"it breaks": {steps: []one{{us, "docs: y"}, {us, "feat(ui)!: x\n\nBREAKING CHANGE: all\nof it\nSpec: 0001"}, {us, "feat: z\n\nSpec: 0001"}},
			want: "feat(ui)!: x\n\ndocs: y\n\nfeat: z\n\nBREAKING CHANGE: all of it\nSpec: 0001\n", wrong: []string{"3 commits become one"}},
		"finished": {steps: []one{{us, "feat(ui): x\n\nRefs: #7"}, {us, "fix(ui): y\n\nFixes: #7\nSpec: 005"}}, given: "feat(ui): z  \r\n\r\n\r\nWhy.\n\nFixes: #7\nSpec: 0005\n\n",
			want: "feat(ui): z\n\nWhy.\n\nFixes: #7\nSpec: 0005\n", who: us},
		"lost": {steps: []one{{us, "feat(ui): x\n\nSpec: 0001"}, {ann, "fix(ui): y\n\nBench: 2 ns -> 1 ns\nReviewed-by: Eve\nAssisted-by: a tool"}}, given: "feat(ui): z\n\nSpec: 0002\n",
			want: "feat(ui): z\n\nSpec: 0002\n", who: ann,
			wrong: []string{"is lost: Spec: 0001", "is lost: Bench: 2 ns -> 1 ns", "is lost: Reviewed-by: Eve", "credit is lost: Assisted-by: a tool"}},
		"a contributor's": {steps: []one{{ann, "fix: x\n\nWhy.\n\nAssisted-by: a tool"}}, want: "fix: x\n\nWhy.\n\nAssisted-by: a tool\n", who: ann},
		"a contributor's, mended": {steps: []one{{ann, "Fixed it\n\nAssisted-by: a tool"}, {us, "test(ui): y"}, {bob, "fix: z"}, {bob, "fix: zz"}},
			given: "fix(ui): x\n\nWhy.\n\nAssisted-by: a tool\nCo-authored-by: Bob <bob@example.org>\n", want: "fix(ui): x\n\nWhy.\n\nAssisted-by: a tool\nCo-authored-by: Bob <bob@example.org>\n", who: ann},
		"a draft of theirs": {steps: []one{{ann, "fix: x\n\nWhy.\nCo-Authored-By: B. <bob@example.org>"}, {bob, "fix: y"}},
			want: "fix: x\n\nWhy.\n\nfix: y\n\nCo-Authored-By: B. <bob@example.org>\n", wrong: []string{"2 commits become one"}},
		"half a footer":  {steps: []one{{us, "fix: x\n\nWhy.\n\nSpec 0001\nBench: 2 ns ->\n 1 ns"}, {us, "fix: y"}}, want: "fix: x\n\nWhy.\n\nSpec 0001\n\nfix: y\n\nBench: 2 ns -> 1 ns\n", wrong: []string{"2 commits become one"}},
		"without a word": {steps: []one{{us, ""}, {us, "fix: y\n\nSpec: 0001"}}, want: "feat/ui/0001-say-bye\n\nfix: y\n\nSpec: 0001\n", wrong: []string{"2 commits become one"}},
		"mended":         {steps: []one{{us, "feat(ui): x\n\nRefs: #7\nSpec: 0001"}}, given: "feat(ui): x\n\nFixes: #7\nSpec: 0001\n", want: "feat(ui): x\n\nFixes: #7\nSpec: 0001\n", who: us},
		"theirs, twice":  {steps: []one{{ann, "fix: x"}, {ann, "fix: y"}}, want: "fix: x\n\nfix: y\n", wrong: []string{"2 commits become one"}},
		"it breaks later": {steps: []one{{us, "feat(ui): x"}, {us, "fix(ui)!: y\n\nBREAKING CHANGE: z"}},
			want: "feat(ui)!: x\n\nfix(ui)!: y\n\nBREAKING CHANGE: z\n", wrong: []string{"2 commits become one"}},
		"our own credit":          {steps: []one{{us, "fix: x\n\nWhy.\n\nAssisted-by: a tool"}}, want: "fix: x\n\nWhy.\n\nAssisted-by: a tool\n", who: us, wrong: []string{"a line that names who or what helped: Assisted-by: a tool"}},
		"a contributor's own way": {steps: []one{{ann, "Fixed it."}}, want: "Fixed it.\n", who: ann, wrong: []string{"no <type>(<scope>)"}},
	} {
		t.Run(name, func(t *testing.T) {
			l := lab.New(t)
			l.Git("switch", "-qc", bye)
			for i, s := range v.steps {
				l.Put("x", strconv.Itoa(i))
				l.Git("add", "x")
				l.Git("commit", "-q", "--allow-empty-message", "--cleanup=verbatim", "--author="+s.who, "-m", s.message)
			}
			var d Landed
			var ps Problems
			alone(l)
			r := at(l)
			p := r.begin(&d, &ps, bye)
			wants(t, "begin", ps)
			s := r.squash(&ps, p, v.given)
			if s.draft {
				ps.tell("x", "%d commits become one", s.steps)
			}
			wants(t, name, ps, v.wrong...)
			if s.message != v.want {
				t.Errorf("%s: %q\nwanted %q", name, s.message, v.want)
			}
			if v.who != "" && s.name+" <"+s.mail+">" != v.who {
				t.Errorf("%s: it is %s's", name, s.name)
			}
		})
	}
}

// TestLandNames: whose a commit is, and what a branch is called, is held to what a message is held to: it comes from others too.
func TestLandNames(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, "true")
	was := l.Git("rev-parse", "trunk")
	dir := branched(l, bye, "Bye", said)
	adds(l, dir, "More", "feat(ui): more\n\nSpec: 0001")
	for name, word := range map[string]string{
		"Eve\x1b[31m <eve@example.org>":    "whose commit it is, on the branch: a character nobody can see: U+001B",
		"Eve\u202e <eve@example.org>":      "whose commit it is, on the branch: a character nobody can see: U+202E",
		"Eve <eve\u200b@example.org>":      "whose commit it is, on the branch: a character nobody can see: U+200B",
		"Zoë \u05d3\u05df <z@example.org>": "",
	} {
		for _, message := range []string{"", said} { // a draft names them as well
			l.Git("-C", dir, "commit", "-q", "--amend", "--no-edit", "--author", name)
			d, ps := at(l).Land(Landing{bye, message, time.Minute})
			if word != "" {
				wants(t, name, ps, word)
			} else if s := words(ps); strings.Contains(s, "nobody can see") {
				t.Errorf("%s: %s", name, s)
			}
			if d.Landed {
				t.Errorf("%s has landed", name)
			}
			if d.Draft != "" {
				os.Remove(d.Draft)
			}
		}
	}
	l.Setenv("GIT_COMMITTER_NAME", "Me\u202e")
	l.Git("-C", dir, "reset", "-q", "--hard", "HEAD~1")
	_, ps := land(l, bye, "")
	wants(t, "who lands", ps, "who lands it: a character nobody can see: U+202E")
	os.Unsetenv("GIT_COMMITTER_NAME")
	for name, word := range map[string]string{"feat/ui/0001-a\u00a0b": "the branch's name has a blank in it", "feat/ui/0001-a\u202eb": "the branch's name: a character nobody can see: U+202E"} {
		l.Git("branch", name, bye)
		d, ps := land(l, name, "")
		if wants(t, name, ps, word); d.Commit != "" {
			t.Errorf("%s: %+v", name, d)
		}
	}
	still(l, "names", was)
}

// TestLandDraft: the draft is a file to be finished, and one that somebody has begun is not written over.
func TestLandDraft(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, "true")
	dir := branched(l, bye, "Bye", said)
	adds(l, dir, "More", "feat(ui): more\n\nSpec: 0002")
	was := l.Git("rev-parse", "trunk")
	d, ps := land(l, bye, "")
	wants(t, "a draft", ps, "2 commits become one")
	if b, err := os.ReadFile(d.Draft); err != nil || string(b) != d.Message || !strings.Contains(words(ps), "--message "+d.Draft) {
		t.Errorf("%v %q\n%s", err, b, words(ps))
	}
	other := branched(l, "feat/ui/0001-say/bye", "Else", said) // and feat/ui/0001-say-bye: each has its own
	adds(l, other, "Els", "feat(ui): else\n\nSpec: 0002")
	e, ps := land(l, "feat/ui/0001-say/bye", "")
	if wants(t, "another's draft", ps, "2 commits become one"); e.Draft == d.Draft {
		t.Errorf("two branches have the draft %s", e.Draft)
	}
	l.Git("worktree", "remove", other)
	l.Git("branch", "-D", "feat/ui/0001-say/bye")
	l.Put(d.Draft, "feat(ui): say both\n\nSpec: 0001\nSpec: 0002\n")
	_, ps = land(l, bye, "")
	wants(t, "it is begun", ps, "there is a draft already", "2 commits become one")
	still(l, "a draft", was)
	b, err := os.ReadFile(d.Draft)
	must(t, err)
	draft := d.Draft
	d, ps = land(l, bye, string(b))
	wants(t, "finished", ps)
	over(l, "finished", was, d)
	if s := l.Git("log", "-1", "--format=%B"); s+"\n" != string(b) {
		t.Error(s)
	}
	if _, err := os.Stat(draft); err == nil {
		t.Error("the draft is left")
	}
}

// TestLandSigned: where git is set to sign commits, this one is signed.
func TestLandSigned(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, "true")
	branched(l, bye, "Bye", said)
	l.Git("config", "commit.gpgSign", "true")
	d, ps := land(l, bye, "")
	wants(t, "land", ps)
	if s := l.Git("cat-file", "commit", d.Commit); !strings.Contains(s, "BEGIN SSH SIGNATURE") {
		t.Error(s)
	}
}

// FuzzDraft: a draft that is taken as it is loses no footer and no credit, whatever a branch's commits say.
func FuzzDraft(f *testing.F) {
	f.Add("feat(ui): add a\n\nWhy.\n\nSpec: 005\nFixes: #7\n", "fix(ui): mend b\n\nRefs: #7\nCo-authored-by: X <x@example.com>\n", true)
	f.Add("feat!: a\n\nBREAKING CHANGE: b\n  c\n", "fixup! feat: a", false)
	f.Add("0", "0\nSpeC 0\n 00000", false)
	f.Add("", "\n\n0:", false)
	f.Add("Merge x", "\r\n\r\nSpec: 1\nSpec: 0001", true)
	f.Add("fix(ui): a\n\nWhy.\n\nFixes: #7", "fix(ui): b\n\nWhy.\n\n🤖 Generated with [a tool](https://example.com)\n\nCo-authored-by: X <x@example.com>\n", true)
	f.Add("0\n\n0:", "0\n\n!Co-Authored-by:", true)
	conf := config.Config{Scopes: []string{"ui"}}
	f.Fuzz(func(t *testing.T, a, b string, guest bool) {
		var steps []step
		for i, text := range []string{a, b} {
			m, _ := grammar.Commit([]byte(text), grammar.Rules{Scopes: conf.Scopes, Contributor: true})
			one := step{name: "Us", mail: "us@example.com", when: "1 +0000", text: text, m: m}
			if guest && i == 1 {
				one.name, one.mail = "Guest", "Guest@example.com"
			}
			steps = append(steps, one)
		}
		ours := map[string]bool{"us@example.com": true}
		var ps, after Problems
		var s, taken squashed
		wording(&ps, &s, steps, ours, "feat/ui/xxx-a", "", conf, true)
		if !s.draft || len(ps) != 0 || guest != (s.name == "Guest") {
			t.Fatalf("%+v %v", s, ps)
		}
		wording(&after, &taken, steps, ours, "feat/ui/xxx-a", s.message, conf, true)
		if taken.message != s.message {
			t.Errorf("%q became %q", s.message, taken.message)
		}
		for _, p := range after {
			if strings.Contains(p.What, "is lost") {
				t.Errorf("%s in %q", p.What, s.message)
			}
		}
	})
}

// FuzzNamed: a name that stands by itself in a file is found, whatever stands around it, and so is a program that go runs there.
func FuzzNamed(f *testing.F) {
	f.Add("set -e\n$top/scripts/x ", "\ngo run ./cmd/y && z")
	f.Add("a: [\"go\", \"run\", \"", "\"]\n-C -C tools go build -o x ./cmd/other")
	f.Fuzz(func(t *testing.T, before, after string) {
		if all := named("sub/x.yml", before+"\nscripts/limits.list "+after); !slices.Contains(all, "scripts/limits.list") || !slices.Contains(all, "sub/scripts/limits.list") {
			t.Errorf("%q %q: %q", before, after, all)
		}
		if all := programs("sub/x.yml", before+"\ngo run ./cmd/check\n"+after); !slices.Contains(all, "cmd/check") || !slices.Contains(all, "sub/cmd/check") {
			t.Errorf("%q %q: %q", before, after, all)
		}
	})
}

// FuzzHushed: a gate's words are told the same however they come, but for what is hidden, and a full disk is seen in any two pieces.
func FuzzHushed(f *testing.F) {
	f.Add("a\nhttps://x:y@example.com/ No space left on device", 20)
	f.Add("write: no space left on device\r\n", 25)
	f.Fuzz(func(t *testing.T, s string, at int) {
		if len(s) > 1<<16 {
			return
		}
		at = max(0, min(at, len(s)))
		var one, two bytes.Buffer
		whole, cut := hushed{to: &one}, hushed{to: &two}
		whole.Write([]byte(s))
		whole.end()
		cut.Write([]byte(s[:at]))
		cut.Write([]byte(s[at:]))
		cut.end()
		if one.String() != two.String() || whole.full != cut.full || whole.full != noSpace.MatchString(s) {
			t.Errorf("%q and %q, %t and %t", one.String(), two.String(), whole.full, cut.full)
		}
	})
}

// TestLabAlone: in the first lab and in a copy, git gets nowhere but to the lab's own origin, whatever PATH is.
func TestLabAlone(t *testing.T) {
	path := os.Getenv("PATH")
	for _, name := range []string{"first", "copy"} {
		t.Run(name, func(t *testing.T) {
			l := lab.New(t)
			t.Setenv("PATH", path)
			if s := os.Getenv("GIT_SSH_COMMAND"); !strings.HasSuffix(s, "/bin/ssh'") || !strings.HasPrefix(s, "'"+filepath.Dir(l.Dir)) {
				t.Fatalf("git's ssh is %q, and not the lab's", s)
			}
			if got := l.Git("ls-remote", "origin", "refs/heads/trunk"); !strings.HasPrefix(got, l.Git("rev-parse", "trunk")) {
				t.Errorf("origin has %q", got)
			}
			for _, url := range []string{"https://alone.invalid/x", "http://alone.invalid/x", "git://alone.invalid/x"} {
				if out, err := exec.Command("git", "ls-remote", url).CombinedOutput(); err == nil || !strings.Contains(string(out), "not allowed") {
					t.Errorf("git asks %s: %v\n%s", url, err, out)
				}
			}
		})
	}
}

// TestLandLent: where the submodule's own history is not there to be asked, that is told and refuses nothing.
func TestLandLent(t *testing.T) {
	for _, how := range []string{"no worktree", "not checked out", "shallow"} {
		l := lab.New(t)
		quick(t)
		l.Git("config", "--global", "protocol.file.allow", "always")
		sub := l.Dir + "-sub"
		l.Git("init", "-q", sub)
		l.Git("-C", sub, "commit", "-q", "--allow-empty", "-m", "1")
		l.Git("submodule", "add", "-q", sub, "sub")
		l.Commit("chore: sub")
		gated(l, "true")
		alone(l)
		dir := branched(l, bye, "Bye", said)
		id := l.Git("rev-parse", "trunk") // no commit of the submodule, and one of the repository around it
		if how == "no worktree" {         // one that is in another checkout alone
			l.Git("-C", "sub", "checkout", "-q", "--detach")
			l.Git("-C", "sub", "commit", "-q", "--allow-empty", "-m", "2")
			id = l.Git("-C", "sub", "rev-parse", "HEAD")
			l.Git("-C", "sub", "checkout", "-q", "--detach", "HEAD~1")
		}
		if how == "shallow" {
			l.Git("-C", dir, "submodule", "update", "-q", "--init")
			l.Git("-C", dir+"/sub", "commit", "-q", "--allow-empty", "-m", "2")
			id = l.Git("-C", dir+"/sub", "rev-parse", "HEAD")
			at := l.Git("-C", dir+"/sub", "rev-parse", "--path-format=absolute", "--git-path", "shallow")
			l.Put(at, l.Git("-C", dir+"/sub", "rev-parse", "HEAD~1")+"\n")
		}
		l.Git("-C", dir, "update-index", "--cacheinfo", "160000,"+id+",sub")
		l.Git("-C", dir, "commit", "-q", "--amend", "--no-edit")
		if how == "no worktree" {
			l.Git("worktree", "remove", "--force", dir)
		}
		d, ps := land(l, bye, "")
		wants(t, how, ps)
		if s := strings.Join(d.Notes, "\n"); !d.Landed || strings.Count(s, "whether others can fetch the commit "+id[:12]+" of the submodule sub is not known") != 1 {
			t.Errorf("%s: %+v", how, d)
		}
	}
}

// TestLandThere: origin's trunk has moved, and it is another's turn at the checkout here: that it has landed is said.
func TestLandThere(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, "true")
	branched(l, bye, "Bye", said)
	was := l.Git("rev-parse", "trunk")
	queue = 50 * time.Millisecond
	var other *os.File
	pause = func(at string) {
		if at == "sent" {
			var err error
			other, err = os.OpenFile(".git/roads/turn", os.O_RDWR, 0)
			must(t, err)
			if got, err := seize(other); !got || err != nil {
				t.Fatal(got, err)
			}
		}
	}
	d, ps := land(l, bye, "")
	wants(t, "another's turn", ps, "it is the turn of ")
	if s := words(ps); d.Landed || !d.There || l.Git("rev-parse", "trunk") != was || !strings.HasSuffix(strings.TrimSpace(strings.Split(s, "=>")[0]), "Origin's trunk has "+d.Commit[:12]+": it has landed there") {
		t.Errorf("%+v\n%s", d, s)
	}
	pause = func(string) {}
	other.Close()
	d, ps = land(l, bye, "")
	wants(t, "again", ps)
	over(l, "again", was, d)
}

// TestLandLeft: a program that a hook has left running does not hold the turn once the landing is done.
func TestLandLeft(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, "true")
	alone(l)
	branched(l, bye, "Bye", said)
	hook, pid := filepath.Join(l.Dir, ".git", "hooks", "post-merge"), filepath.Join(l.GitHub, "pid")
	l.Put(hook, "#!/bin/sh\nsleep 60 >/dev/null 2>&1 &\necho $! >'"+pid+"'\n")
	must(t, os.Chmod(hook, 0o755))
	_, ps := land(l, bye, "")
	wants(t, "land", ps)
	b, err := os.ReadFile(pid)
	must(t, err)
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	must(t, err)
	defer signalTo(n, os.Kill)
	must(t, signalTo(n, syscall.Signal(0))) // it is there
	f, err := os.OpenFile(".git/roads/turn", os.O_RDWR, 0)
	must(t, err)
	defer f.Close()
	if got, err := seize(f); !got || err != nil {
		t.Errorf("the turn is still held: %v %v", got, err)
	}
}

// TestLandCut: a clone that is cut off above the place where the branch left trunk is told from a branch of another repository.
func TestLandCut(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, "true")
	alone(l)
	branched(l, bye, "Bye", said)
	l.Put("lib.go", "package lib\n")
	l.Commit("chore: x")
	l.Put(".git/shallow", l.Git("rev-parse", "trunk")+"\n")
	_, ps := land(l, bye, "")
	wants(t, "cut off", ps, "this clone is shallow, and is cut off above the commit where "+bye+" left trunk")
}

// TestLandAsksOrigin: a gate that wants a remote is told why there is none; one that fails otherwise is not.
func TestLandAsksOrigin(t *testing.T) {
	for line, none := range map[string]bool{"git fetch origin": true, "git push": true, "git remote get-url origin": true, "echo no origin; false": false} {
		l := lab.New(t)
		quick(t)
		gated(l, line)
		branched(l, bye, "Bye", said)
		_, ps := land(l, bye, "")
		if wants(t, line, ps, "gate gate: "); strings.Contains(words(ps), "the clone that a gate runs in has none, on purpose") != none {
			t.Errorf("%s: %s", line, words(ps))
		}
	}
}

// TestLandPapers: whether a feat has to name its spec is said by the tree that lands: a branch that brings the first one is held to it.
func TestLandPapers(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, "true")
	alone(l)
	dir := branched(l, bye, "Bye", "feat(ui): say bye\n\nNobody could.")
	r := at(l)
	_, ps := r.Land(Landing{bye, "", time.Minute})
	wants(t, "none", ps, "ROADS_MERGE_APPROVED")
	l.Put(dir+"/docs/specs/README.md", "# What stands here\n")
	l.Git("-C", dir, "add", "-A")
	l.Git("-C", dir, "commit", "-q", "--amend", "--no-edit")
	_, ps = r.Land(Landing{bye, "", time.Minute})
	wants(t, "a page about them", ps, "ROADS_MERGE_APPROVED")
	l.Put(dir+"/docs/specs/0001-bye.md", "Status: building\n")
	l.Git("-C", dir, "add", "-A")
	l.Git("-C", dir, "commit", "-q", "--amend", "--no-edit")
	_, ps = land(l, bye, "")
	wants(t, "one", ps, "a feat says where it comes from")
}

// TestLandShut: nothing is pushed where this shell lets nobody ask GitHub: its answer would be waited for in vain.
func TestLandShut(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, "true")
	branched(l, bye, "Bye", said)
	r := at(l)
	r.Public.Hub = ""
	l.Setenv(Merge, "1")
	d, ps := r.Land(Landing{bye, "", 5 * time.Second})
	wants(t, "shut", ps, "does not let https://github.com/ be asked")
	if s := l.Git("ls-remote", l.Origin, "refs/heads/land/*"); s != "" || d.There || d.Landed || l.Asked("asked") != "" {
		t.Errorf("%s %+v", s, d)
	}
}
