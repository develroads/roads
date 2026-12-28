package main

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/develroads/roads/internal/public"
)

// hideMail is a setting of GitHub that no command here can see, and that a person has to.
const hideMail = `https://github.com/settings/emails, "Keep my email addresses private"`

// TestPublicCommands: from a private repository to a public one by the commands alone, in words and as JSON. The names are invented.
func TestPublicCommands(t *testing.T) {
	free(t)
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(top)
	t.Setenv("HOME", top+"/home") // a temporary directory may be under the real one, and a path there is said by ~
	t.Setenv(public.PlaceVar, top+"/lists")
	put(t, top+"/lists/names.txt", "kestrel\n")
	put(t, top+"/lists/addresses.txt", "Some Body <1+some-body@users.noreply.github.com>\n")
	must(t, "git", "init", "-q", "--bare", "-b", "trunk", top+"/kite.git")
	must(t, "git", "init", "-q", "-b", "trunk", top+"/priv")
	t.Chdir(top + "/priv")
	put(t, "roads.json", `{"module": "github.com/birds/kite", "scopes": ["repo"]}`)
	put(t, "README.md", "# Kite\n")
	put(t, "notes/plan.md", "as the kestrel does\n")
	put(t, ".public-exclude", "notes/\n")
	must(t, "git", "add", "-A")
	must(t, "git", "commit", "-qm", "chore: begin")

	if err := os.Stderr; err == os.Stdout { // go test -json makes one of the two
		os.Stderr = os.NewFile(2, "stderr")
		t.Cleanup(func() { os.Stderr = err })
	}
	terminal, told, secret := true, true, false
	seen = func(f *os.File) bool { return f == os.Stdout && terminal || f == os.Stderr && told }
	secrets = func(string) ([]public.Secret, error) {
		all := []public.Secret{{Rule: "planted", File: "planted", Line: 1}}
		if secret {
			all = append(all, public.Secret{Rule: "some-key", File: "0", Line: 1})
		}
		return all, nil
	}
	expected = func(module, url string) bool { return module == "github.com/birds/kite" && url == top+"/kite.git" }
	t.Cleanup(func() { expected, secrets, seen = public.GitHub, public.Gitleaks, func(*os.File) bool { return false } })

	says(t, 2, "", "public build trunk", "--dir")
	says(t, 2, "", "public build trunk --dir ../pub --date 24.12.2026", "a date: 2026-12-24")
	says(t, 1, "", "public build none --dir ../pub", "public build: refused", "no such commit")
	says(t, 0, "", "public build trunk --dir ../pub --date 2026-12-24", "2 files, by Some Body <1+some-body@users.noreply.github.com>, 2026-12-24T00:00:00Z",
		"2 files stay private: .public-exclude, notes/plan.md", "Nobody has looked through it yet")
	terminal = false
	says(t, 0, "", "public build trunk --dir ../pub2", "2 files stay private\n", "!notes", "T00:00:00Z\n")
	head, err := run(t, "git", "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(head)
	}
	must(t, "git", "update-index", "--add", "--cacheinfo", "160000,"+strings.TrimSpace(head)+",kestrel")
	must(t, "git", "commit", "-qm", "chore: x")
	says(t, 1, "", "public build trunk --dir ../pub3", "kestrel is no plain file")
	terminal, told = true, false
	says(t, 1, "", "public build trunk --dir ../pub3", "a private name, which is not said here", "!kestrel")
	told = true
	says(t, 1, "", "public build trunk --dir ../pub3 --json", "a private name, which is not said here", "!kestrel")
	must(t, "git", "reset", "-q", "--hard", "HEAD~1")

	t.Chdir(top + "/pub")
	must(t, "git", "remote", "add", "origin", top+"/kite.git")
	says(t, 0, "", "public leaks", "leaks: 1 commits, 2 files, 0 tags, 1 private names looked for: 0 finds, in "+shown(t, ".")+"\n", "!not known")
	says(t, 0, "", "public addresses", "1+some-body@users.noreply.github.com: may be public, 2 times, first in commit ", "Origin's pull requests were not asked: --remote does\n", hideMail)
	if code, out, errOut := roads("", "public", "addresses", "--remote"); code != 0 || errOut != "== this asks origin\n" || !strings.Contains(out, hideMail) || strings.Contains(out, "--remote does") {
		t.Errorf("%d\n%s%s", code, out, errOut)
	}
	says(t, 1, "", "public push", "would push the commit ", "would push no tag", "a maintainer's own word for this push first", "it is no approval", hideMail, "!done")
	_, out, _ := roads("", "public", "push", "--json")
	var pushed struct {
		OK       bool
		Unseen   string
		Problems []struct{ What, Fix string }
		Push     struct {
			Steps []string
			Done  bool
			Leaks struct{ Commits int }
		}
	}
	if err := json.Unmarshal([]byte(out), &pushed, json.MatchCaseInsensitiveNames(true)); err != nil || pushed.OK || !strings.Contains(pushed.Unseen, hideMail) || pushed.Push.Done || len(pushed.Problems) != 1 || len(pushed.Push.Steps) != 3 || pushed.Push.Leaks.Commits != 1 {
		t.Errorf("%v\n%s", err, out)
	}
	if head, err = run(t, "git", "rev-parse", "HEAD"); err != nil {
		t.Fatal(head)
	}
	t.Setenv(public.Approved, head[:12])
	says(t, 0, "", "public push", "would push the commit "+head[:12], "done: "+top+"/kite.git has "+strings.TrimSpace(head)+" as trunk")

	put(t, "a.md", "\nthe kes-trel\x1b[31m kestrel at a@b.example\n")
	put(t, "kestrel.md", "x\n")
	put(t, "a.png", "x\n")
	esc, _ := odd(t)
	put(t, "odd"+esc+".md", "a kestrel\n")
	must(t, "git", "add", "-A")
	must(t, "git", "commit", "-qm", "fix: x")
	secret = true
	says(t, 1, "", "public leaks HEAD", "name: a.md:2: kestrel x2\n    a private name, names.txt:1, in ", "address: a.md:2: a@b.example\n", "name: kestrel.md: kestrel\n    a private name, names.txt:1, in the file's name, in ",
		"image: a.png\n    a picture, and what else is in its file: a person has to look, 587be6b4c3f93f93c489c0111bba5596147a26cb, in ", "secret: ", "a secret, by gitleaks: some-key", " finds, in "+shown(t, "."), "!\x1b")
	says(t, 1, "", "public addresses trunk", "t@example.com: may NOT be public, 2 times", "public addresses: refused")
	must(t, "git", "push", "-q", "origin", "trunk:refs/pull/3/merge")
	says(t, 1, "", "public addresses "+head[:12]+" --remote", "t@example.com: may NOT be public, 2 times, first in pull request 3, commit ", "can be fetched from origin")
	says(t, 1, "", "public push", " finds of what may not be public", "1 addresses that may not", "!kestrel")
	for _, line := range []string{"public leaks", "public addresses", "public leaks --json", "public addresses --json", "public push --json"} {
		terminal = strings.Contains(line, "json") // JSON never holds a name, whoever reads it
		says(t, 1, "", line, "!kestrel", "!@b.example", "!@example.com", "!\x1b")
	}
	terminal = false
	says(t, 1, "", "public leaks", "name: a.md:2 x2\n    a private name, names.txt:1, in ", "name: file ")
	says(t, 1, "", "public addresses", "(not shown): may NOT be public")

	_, out, _ = roads("", "public", "leaks", "--json")
	var looked struct {
		OK    bool
		Leaks struct {
			Linked   bool
			Findings []public.Finding
		}
	}
	if err := json.Unmarshal([]byte(out), &looked); err != nil || looked.OK || !strings.HasPrefix(out, `{"leaks":`) {
		t.Errorf("%v\n%s", err, out)
	}
	if err := json.Unmarshal([]byte(strings.ReplaceAll(out, `"leaks":`, `"Leaks":`)), &looked, json.MatchCaseInsensitiveNames(true)); err != nil || !looked.Leaks.Linked ||
		!slices.ContainsFunc(looked.Leaks.Findings, func(f public.Finding) bool {
			return f.Kind == "name" && f.File == "a.md" && f.List == "names.txt:1" && f.Count == 2
		}) {
		t.Errorf("%v\n%s", err, out)
	}

	must(t, "git", "config", "--unset", "roads.private")
	says(t, 1, "", "public leaks", "Of which private repository this is the public one is not known")
	os.Remove(top + "/lists/names.txt")
	for _, line := range []string{"public leaks", "public addresses", "public push", "public build trunk --dir ../pub3"} {
		says(t, 1, "", line, "$ROADS_PRIVATE/names.txt is missing: without it nothing is looked for", "docs/going-public.md", "!0 finds")
	}
}

// TestShortWords: that a name was not looked for is said by leaks, and by a push, which looks too.
func TestShortWords(t *testing.T) {
	const want = "NOT looked for: 2 names of this machine or its user"
	for name, s := range map[string]string{"leaks": lookedWords(public.Looked{Files: 1, Short: 2}), "push": pushWords(public.Pushed{Looked: public.Looked{Short: 2}})} {
		if !strings.Contains(s, want) {
			t.Errorf("%s: %s", name, s)
		}
	}
	if s := lookedWords(public.Looked{Files: 1}); strings.Contains(s, "NOT") {
		t.Error(s)
	}
}

// real is a directory as leaks says it.
func real(t *testing.T, dir string) string {
	t.Helper()
	dir, err := filepath.Abs(dir)
	if err == nil {
		dir, err = filepath.EvalSymlinks(dir)
	}
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// shown is a directory as a person reads it: from ~ where it is in the home directory, as a temporary one is on Windows.
func shown(t *testing.T, dir string) string {
	t.Helper()
	dir = real(t, dir)
	if home, err := os.UserHomeDir(); err == nil {
		if home, err = filepath.EvalSymlinks(home); err == nil {
			if rel, err := filepath.Rel(home, dir); err == nil && filepath.IsLocal(rel) {
				return "~/" + filepath.ToSlash(rel)
			}
		}
	}
	return dir
}
