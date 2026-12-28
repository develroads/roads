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
	"github.com/develroads/roads/internal/release/lab"
)

func TestMain(m *testing.M) { lab.Main(m) }

// TestReleaseCommands: two releases by the commands alone, from a changeset to what a stranger gets, in words and as JSON.
func TestReleaseCommands(t *testing.T) {
	l := labbed(t)
	l.RealTools()
	show := func(code int, line string, words ...string) {
		t.Helper()
		got, out, errOut := roads("", strings.Fields(line)...)
		t.Logf("$ roads %s\n%s%s", line, out, errOut)
		if got != code {
			t.Fatalf("roads %s: exit %d, not %d", line, got, code)
		}
		for _, w := range words {
			w, not := strings.CutPrefix(w, "!")
			if strings.Contains(out+errOut, w) == not {
				t.Errorf("roads %s: %q, wanted: %v", line, w, !not)
			}
		}
	}
	show(0, "release status", "v0.1.0, if it were prepared now", "The first words.", "code: ", "vet: to be run: go vet ./...")
	show(0, "release prepare --dry-run", "nothing made. It would be v0.1.0")
	show(1, "release prepare v0.0.1", "release prepare: refused: v0.0.1", "too low")
	show(0, "release prepare", "v0.1.0 is on chore/repo/xxx-release-v0-1-0, in "+l.Dir+"-wt/release-v0.1.0", "roads release check v0.1.0")
	l.Land("chore/repo/xxx-release-v0-1-0", "chore(repo): release v0.1.0")
	show(0, "release status", "v0.1.0 is prepared, and has no tag here")
	show(1, "release tag v0.1.0", "would sign the tag v0.1.0 on ", "would push it", "ROADS_RELEASE_APPROVED", "it is no approval", "nothing remembers that v0.1.0 was checked")
	show(0, "release check v0.1.0", "vet: passed for this code", "v0.1.0 is remembered as checked", "== gorelease")
	show(1, "release tag v0.1.0", "a maintainer's own word for v0.1.0 first", "!nothing remembers")
	t.Setenv(release.Approved, "v0.1.0")
	l.GitHubSays("broken", "HTTP 500\x1b[31m")
	show(1, "release tag v0.1.0", "done: sign the tag", "done: push it", "NOT seen done: make its page", "release tag: NOT finished: v0.1.0", "\n  | HTTP 500?[31m", "roads release page v0.1.0", "!\x1b")
	must(t, "rm", l.GitHub+"/broken")
	show(0, "release page v0.1.0", "done: make the page", "https://github.com/example/lib/releases/tag/v0.1.0", "roads release verify v0.1.0")

	w := l.World("v0.1.0")
	world = release.Public{Proxy: w.Proxy, Log: w.Log, Hub: w.Hub}
	show(0, "release verify v0.1.0", "v0.1.0 comes from our commit "+l.Git("rev-parse", "trunk"), "h1:", "prints: hello")
	l.GitHubSays("visibility", "PRIVATE")
	show(1, "release verify v0.1.0", "is PRIVATE on GitHub", "nothing was asked", "!comes from")
	l.GitHubSays("visibility", "PUBLIC")
	show(0, "release status", "nothing to release")
	show(1, "release prepare", "nothing to release")

	os.Unsetenv(release.Approved)
	show(0, "change fixed Hello is said once.")
	l.Commit("fix(ui): say it once")
	l.Git("push", "-q", "origin", "trunk")
	read := func(code int, line string) map[string]any {
		t.Helper()
		got, out, errOut := roads("", strings.Fields(line+" --json")...)
		var m struct {
			OK       bool
			Problems []struct {
				Line      int
				What, Fix string
			}
			Release map[string]any
		}
		if err := json.Unmarshal([]byte(out), &m, json.MatchCaseInsensitiveNames(true)); err != nil || got != code || m.OK != (code == 0) || (len(m.Problems) == 0) != m.OK {
			t.Fatalf("roads %s: exit %d, %v\n%s%s", line, got, err, out, errOut)
		}
		var value, schema any
		cmd := releaseCmd.Subs[slices.IndexFunc(releaseCmd.Subs, func(c *iskra.Cmd) bool { return c.Name == strings.Fields(line)[1] })]
		if err := errors.Join(json.Unmarshal([]byte(out), &value), json.Unmarshal([]byte(cmd.Output), &schema)); err != nil {
			t.Fatal(err)
		}
		fits(t, line, schema.(map[string]any), value)
		return m.Release
	}
	if m := read(0, "release status"); m["state"] != "changes" || m["version"] != "v0.1.1" {
		t.Error(m)
	}
	if m := read(0, "release prepare"); m["done"] != true || m["branch"] != "chore/repo/xxx-release-v0-1-1" {
		t.Error(m)
	}
	l.Land("chore/repo/xxx-release-v0-1-1", "chore(repo): release v0.1.1")
	if m := read(0, "release check v0.1.1"); m["tree"] != l.Git("rev-parse", "HEAD^{tree}") {
		t.Error(m)
	}
	if m := read(1, "release tag v0.1.1"); m["done"] != 0.0 || len(m["steps"].([]any)) != 3 {
		t.Error(m)
	}
	t.Setenv(release.Approved, "v0.1.1")
	must(t, "rm", l.GitHub+"/page") // the other version's
	l.Git("tag", "-d", "v0.1.0")    // origin's counts, not this clone's
	if m := read(0, "release tag v0.1.1"); m["done"] != 3.0 {
		t.Error(m)
	}
	if m := read(1, "release page v0.2.0"); m["done"] != 0.0 {
		t.Error(m)
	}
	w = l.World("v0.1.1")
	world = release.Public{Proxy: w.Proxy, Log: w.Log, Hub: w.Hub}
	if m := read(0, "release verify v0.1.1"); m["printed"] != "hello" {
		t.Error(m)
	}
}

// fits holds a value to its schema: an object has the fields that are named, all of them and no others.
func fits(t *testing.T, at string, schema map[string]any, v any) {
	t.Helper()
	switch v := v.(type) {
	case map[string]any:
		named, _ := schema["properties"].(map[string]any)
		for k := range named {
			if _, ok := v[k]; !ok {
				t.Errorf("%s: the schema has %s, and the answer has not", at, k)
			}
		}
		for k, x := range v {
			if s, ok := named[k].(map[string]any); ok {
				fits(t, at+"."+k, s, x)
			} else {
				t.Errorf("%s: the answer has %s, and the schema has not", at, k)
			}
		}
	case []any:
		items, _ := schema["items"].(map[string]any)
		for _, x := range v {
			fits(t, at+"[]", items, x)
		}
	}
}

// TestReleaseBare: a release without a page ends with what its repository can check, and not with verify, which refuses it.
func TestReleaseBare(t *testing.T) {
	l := labbed(t)
	l.Settings(`{"name": "x", "command": ["true"]}`, `, "page": false`)
	l.Commit("chore: no page")
	l.Git("push", "-q", "origin", "trunk")
	t.Setenv(release.Approved, "v0.1.0")
	out := ""
	for _, line := range []string{"release prepare", "release check v0.1.0", "release tag v0.1.0"} {
		code, s, errOut := roads("", strings.Fields(line)...)
		if code != 0 {
			t.Fatalf("roads %s: %d\n%s%s", line, code, s, errOut)
		}
		if out = s; line == "release prepare" {
			l.Land("chore/repo/xxx-release-v0-1-0", "chore(repo): release v0.1.0")
		}
	}
	const hand = "Who may read the repository checks it so: git -c gpg.ssh.allowedSignersFile=docs/release-signers verify-tag v0.1.0\n"
	if !strings.HasSuffix(out, "done: push it to origin. From then on it is public for good, wherever the repository is\nThat is the whole release. "+hand) || strings.Contains(out, "release verify") {
		t.Error(out)
	}
}

// TestReleaseSafe: what a changeset or roads.json holds reaches the terminal as text.
func TestReleaseSafe(t *testing.T) {
	repository(t)
	put(t, "CHANGELOG.md", "# Changelog\n\n## [Unreleased]\n")
	put(t, "roads.json", `{"module": "github.com/develroads/x", "scopes": ["repo"], "gates": [{"name": "a", "command": ["\u001b[31m"]}]}`)
	says(t, 0, "", "release status", "to be run: ?[31m", "!\x1b")
}

// TestReleaseBytes: what a program prints may be no text, and the answer is JSON all the same.
func TestReleaseBytes(t *testing.T) {
	l := labbed(t)
	l.Put("examples/hello/say.go", "package main\n\nimport \"os\"\n\nfunc say(s string) { os.Stdout.WriteString(\"\\xff\\xfe\\n\") }\n")
	l.Commit("chore: bytes")
	l.Git("push", "-q", "origin", "trunk")
	if code, _, e := roads("", "release", "prepare"); code != 0 {
		t.Fatal(e)
	}
	t.Chdir(l.Dir + "-wt/release-v0.1.0")
	code, out, e := roads("", "release", "check", "v0.1.0", "--json")
	var v struct{ Problems []struct{ What string } }
	if err := json.Unmarshal([]byte(out), &v, json.MatchCaseInsensitiveNames(true)); err != nil || code != 1 || len(v.Problems) != 1 || !strings.Contains(v.Problems[0].What, "but:\n\ufffd\ufffd") {
		t.Errorf("%d, %v: %s%s", code, err, out, e)
	}
}

// TestReleaseElsewhere: a fuzz target that is not run here is told.
func TestReleaseElsewhere(t *testing.T) {
	repository(t)
	put(t, "CHANGELOG.md", "# Changelog\n\n## [Unreleased]\n")
	put(t, "go.mod", "module github.com/develroads/x\n\ngo 1.27\n")
	put(t, "a_test.go", "package x\n\nimport \"testing\"\n\nfunc FuzzHere(f *testing.F) {}\n")
	put(t, "b_test.go", "//go:build ignore\n\npackage x\n\nimport \"testing\"\n\nfunc FuzzThere(f *testing.F) {}\n")
	put(t, "roads.json", `{"module": "github.com/develroads/x", "scopes": ["repo"], "gates": [{"name": "fuzz", "campaign": "1s"}]}`)
	must(t, "git", "add", "-A")
	must(t, "git", "commit", "-qm", "chore: x")
	says(t, 0, "", "release status", "to be run: github.com/develroads/x FuzzHere", "NOT run here, this system does not build them: b_test.go FuzzThere")
}

// TestReleaseLine: a version is asked for as its tag is written, and what cannot be taken back is no tool of an agent's.
func TestReleaseLine(t *testing.T) {
	repository(t)
	for _, line := range []string{"release tag", "release tag 0.1.0", "release check v0.1", "release verify v0.1.0-rc.1", "release prepare next"} {
		says(t, 2, "", line, "ersion")
	}
	for _, c := range releaseCmd.Subs {
		if slices.Contains([]string{"tag", "page", "check"}, c.Name) != c.NoTool {
			t.Errorf("%s: NoTool is %v", c.Name, c.NoTool)
		}
		if strings.Contains(c.Long, "is no approval") != (c.Effect == iskra.Destructive) {
			t.Errorf("%s: what the variable is, and is not", c.Name)
		}
	}
}

// labbed is a lab, whose GitHub the commands ask in place of the real one.
func labbed(t *testing.T) *lab.Lab {
	l := lab.New(t)
	world.Hub = l.Hub()
	t.Cleanup(func() { world = release.Go })
	return l
}
