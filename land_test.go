package main

import (
	"encoding/json/v2"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/develroads/iskra"

	"github.com/develroads/roads/internal/release"
)

// answered runs a line with --json, holds what it prints to its command's schema, and gives what is under key.
func answered(t *testing.T, code int, line, key string) map[string]any {
	t.Helper()
	got, out, errOut := roads("", strings.Fields(line+" --json")...)
	var value map[string]any
	var schema any
	cmd := root.Subs[slices.IndexFunc(root.Subs, func(c *iskra.Cmd) bool { return c.Name == strings.Fields(line)[0] })]
	if err := errors.Join(json.Unmarshal([]byte(out), &value), json.Unmarshal([]byte(cmd.Output), &schema)); err != nil || got != code || value["ok"] != (len(value["problems"].([]any)) == 0) {
		t.Fatalf("roads %s: exit %d, %v\n%s%s", line, got, err, out, errOut)
	}
	fits(t, line, schema.(map[string]any), value)
	return value[key].(map[string]any)
}

// lands is says for a line that is good, and tells on the other stream how it goes.
func lands(t *testing.T, in, line string, words ...string) {
	t.Helper()
	code, out, errOut := roads(in, strings.Fields(line)...)
	for _, w := range words {
		w, not := strings.CutPrefix(w, "!")
		if code != 0 || strings.Contains(out, w) == not {
			t.Errorf("roads %s: exit %d, %q, wanted: %v\n%s%s", line, code, w, !not, out, errOut)
		}
	}
}

func TestLandCommand(t *testing.T) {
	l := labbed(t)
	l.Settings(`{"name": "vet", "command": ["go", "vet", "./..."]}`, `, "land": ["vet"]`)
	l.Commit("chore: a gate")
	l.Git("push", "-q", "origin", "trunk")
	const branch = "feat/ui/0001-say-bye"
	l.Git("worktree", "add", "-q", "-b", branch, l.Dir+"-wt/bye")
	add := func(name, message string) {
		t.Helper()
		l.Put(l.Dir+"-wt/bye/"+name+".go", "package lib\n\n// "+name+" is one.\nconst "+name+" = 1\n")
		l.Put(l.Dir+"-wt/bye/.changes/"+name+".md", "---\nkind: added\n---\n\n`"+name+"`.\n")
		l.Git("-C", l.Dir+"-wt/bye", "add", "-A")
		l.Git("-C", l.Dir+"-wt/bye", "commit", "-qm", message)
	}
	add("Bye", "feat(ui): say bye\n\nSpec: 0001")
	says(t, 1, "", "land", "roads land: NOT landed: trunk", "this checkout is on trunk")
	says(t, 2, "", "land "+branch+" --limit soon", "a time such as 90m")
	says(t, 2, "", "land "+branch+" --limit 1ms", "a time such as 90m")
	says(t, 1, "", "land "+branch, "To look on: tail -f ", "== vet: go vet ./...", "vet: passed for this code", "roads land: NOT landed: "+branch, "ROADS_MERGE_APPROVED is not 1", "it is no approval", "!is on trunk")
	if d := answered(t, 1, "land "+branch, "land"); d["landed"] != false || d["commit"] == "" || d["message"] != "feat(ui): say bye\n\nSpec: 0001\n" || len(d["notes"].([]any)) != 1 {
		t.Error(d)
	}
	add("More", "feat(ui): say \x1b[31mmore\n\nSpec: 0001")
	t.Setenv(release.Merge, "1")
	says(t, 1, "", "land "+branch, "feat..ui..0001-say-bye.txt:\n\nfeat(ui): say bye\n\nfeat(ui): say ?[31mmore\n\nSpec: 0001\n", "2 commits become one", "--message ", "!\x1b")
	says(t, 1, "", "land "+branch+" --message none.txt", "none.txt")
	says(t, 1, " \n", "land "+branch+" --message -", "- holds no message")
	lands(t, "feat(ui): say both\n\nSpec: 0001\n", "land "+branch+" --message -", branch+" is on trunk as ", ": feat(ui): say both\n", "the branch is gone; its own commits end in ")
	if s := l.Git("log", "-2", "--format=%s"); s != "feat(ui): say both\nchore: a gate" {
		t.Error(s)
	}
	l.Git("worktree", "add", "-q", "-b", branch, l.Dir+"-wt/bye")
	add("Third", "feat(ui): say it thrice\n\nSpec: 0001")
	l.Put(l.Dir+"-wt/bye/.env", "x")
	l.Put(l.Dir+"/.git/info/exclude", ".env\n")
	if d := answered(t, 0, "land "+branch, "land"); d["landed"] != true || d["removed"] != false {
		t.Error(d)
	}
	lands(t, "", "land "+branch, "is on trunk as ", ": feat(ui): say it thrice\n", "stays: in its worktree", "!the branch is gone")
	l.Git("branch", "feat/ui/x\u202ey", "trunk") // git takes such a name, and a terminal would turn what follows
	says(t, 1, "", "land feat/ui/x\u202ey", "NOT landed: feat/ui/x?y\n", "nobody can see: U+202E", "!\u202e")
	const odd = "x\u202ey.txt" // and such a file
	l.Put(l.Dir+"-wt/bye/"+odd, "theirs\n")
	add("Fourth", "feat(ui): say it once more\n\nSpec: 0001")
	l.Put(odd, "ours\n")
	says(t, 1, "", "land "+branch, "write over: x?y.txt", " diff -- 'x?y.txt', and ", "!\u202e")
	if !landCmd.NoTool || landCmd.Effect != iskra.Destructive || !strings.Contains(landCmd.Long, "is no approval") {
		t.Error("what cannot be taken back is no tool of an agent's")
	}
}

func TestSetupCommands(t *testing.T) {
	free(t)
	t.Setenv("GIT_CEILING_DIRECTORIES", os.TempDir())
	t.Chdir(t.TempDir())
	says(t, 1, "", "init", "no module is named", "roads init: nothing written", "!  nothing is switched on")
	put(t, "tools/roads/go.mod", "module github.com/example/x/tools/roads\n") // no proxy is asked then
	put(t, "SECURITY.md", "mine \x1b[31m\n")
	says(t, 0, "", "init github.com/example/x --dry-run", "new: roads.json\n", "own", "-mine ?[31m\n", "nothing written\n", "!\x1b")
	if _, err := os.Stat("roads.json"); err == nil {
		t.Error("a dry run wrote")
	}
	says(t, 0, "", "init github.com/example/x", "new: roads.json\n", "SECURITY.md: it was here before roads, and is left as it is", "\nwritten\n", "nothing is switched on")
	says(t, 1, "", "init --take SECURITY.md --take roads.json", "SECURITY.md is not committed", "roads.json is none of roads's files")
	says(t, 0, "", "sync", "nothing to write: all is as roads has it, or the repository's own", "SECURITY.md: it was here")
	says(t, 0, "", "sync --dry-run", "nothing to write")
	must(t, "git", "add", "-A")
	must(t, "git", "commit", "-qm", "chore: begin")
	if d := answered(t, 0, "init --take SECURITY.md --dry-run", "files"); d["written"] != false || len(d["changes"].([]any)) < 15 {
		t.Error(d)
	}
	put(t, "roads.json", `{"module": "github.com/example/y", "scopes": ["repo"]}`)
	says(t, 1, "", "sync --dry-run", "update: .github/ISSUE_TEMPLATE/config.yml", "-    url: https://github.com/example/x/", "+    url: https://github.com/example/y/")
	if d := answered(t, 0, "sync", "files"); d["written"] != true {
		t.Error(d)
	}
	says(t, 0, "", "sync", "nothing to write")
}
