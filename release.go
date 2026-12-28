package main

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strings"

	"github.com/develroads/iskra"

	"github.com/develroads/roads/internal/changes"
	"github.com/develroads/roads/internal/grammar"
	"github.com/develroads/roads/internal/release"
)

// world is where verify asks; a test has one of its own.
var world = release.Go

var releaseLine struct {
	version string
	dryRun  bool
}

const (
	gatesSchema = `"gates":{"type":"array","items":{"type":"object","properties":{"name":{"type":"string"},"kind":{"enum":["command","campaign","record"]},` +
		`"done":{"type":"boolean","description":"passed for what is committed here"},"left":{"type":"array","items":{"type":"string"}},"why":{"type":"string"},` +
		`"not":{"type":"array","items":{"type":"string"},"description":"fuzz targets that this system does not build"}}}}`
	tagSchema = `{"type":"object","properties":{"ok":{"type":"boolean"},` + problems + `,"release":{"type":"object","properties":{` +
		`"version":{"type":"string"},"commit":{"type":"string"},"tagger":{"type":"string"},"steps":{"type":"array","items":{"type":"string"}},` +
		`"done":{"type":"integer","description":"how many of the steps"},"page":{"type":"string"}}}}}`
	approval = "Without ROADS_RELEASE_APPROVED=vX.Y.Z it shows what it would do, and all that stands in the way, and\n" +
		"does nothing. That variable stops accidents and is no approval: the approval is a maintainer's own\n" +
		"word for this version, asked for each time.\n"
)

var versionArg = iskra.Arg{Name: "version", Str: &releaseLine.version, Help: "vX.Y.Z", Why: "a version: vX.Y.Z",
	Check: func(s string) bool { _, err := changes.ParseVersion(s); return err == nil && s[0] == 'v' }}

func exits(good, bad string) []iskra.Exit {
	return []iskra.Exit{{Code: 0, Means: good}, {Code: 1, Means: bad}, {Code: 2, Means: "usage"}}
}

var releaseCmd = iskra.Cmd{
	Name: "release", Help: "from the changesets to a version that anybody can check",
	Subs: []*iskra.Cmd{
		{
			Name: "status", Help: "the next version, its changelog, and which gates it has passed", Effect: iskra.Read, Run: runReleaseStatus,
			Long: "It asks nobody but this checkout, and speaks of its last commit. The code it prints is what\n" +
				"a file of measurements has to name, on a line of its own: code: …\n",
			Exits: exits("told, also that there is nothing to release", "it could not be told"),
			Output: `{"type":"object","properties":{"ok":{"type":"boolean"},` + problems + `,"release":{"type":"object","properties":{` +
				`"state":{"enum":["nothing","changes","prepared"]},"version":{"type":"string"},"section":{"type":"string"},"code":{"type":"string"},` + gatesSchema + `}}}}`,
		},
		{
			Name: "prepare", Help: "make the release's branch: its section of the changelog, and no changeset", Effect: iskra.Write, Run: runReleasePrepare,
			Long: "One commit on a branch in a worktree of its own, from a clean trunk that is origin's. Before it\n" +
				"the API is compared with the last release's: what came, went or changed has to be named in the\nchangesets.\n",
			Flags:    []iskra.Flag{{Name: "dry-run", Bool: &releaseLine.dryRun, Role: iskra.RolePlan, Help: "check and show it, make nothing"}},
			Args:     []iskra.Arg{optional(versionArg, "a higher one than the changesets ask for: the next minor, or v1.0.0")},
			Exits:    exits("made", "refused, and nothing is left of it"),
			Examples: []iskra.Example{{Line: "release prepare", Help: "the version the changesets ask for"}},
			Output: `{"type":"object","properties":{"ok":{"type":"boolean"},` + problems + `,"release":{"type":"object","properties":{` +
				`"version":{"type":"string"},"branch":{"type":"string"},"dir":{"type":"string"},"section":{"type":"string"},"done":{"type":"boolean"}}}}}`,
		},
		{
			Name: "check", Help: "run the gates of roads.json, and hold the code to the version", Effect: iskra.Write, NoTool: true, Run: runReleaseCheck,
			Long: "The API must be what the changelog says, go.mod good for its users, and no known fault called.\n" +
				"What has passed is remembered beside git's own files: a command for this tree, a fuzz target for the\n" +
				"code it is built from. So it can be stopped, and goes on where it was. It may take hours.\n",
			Args:  []iskra.Arg{versionArg},
			Exits: exits("all passed, and that is remembered for this version and tree", "something did not"),
			Output: `{"type":"object","properties":{"ok":{"type":"boolean"},` + problems + `,"release":{"type":"object","properties":{` +
				`"version":{"type":"string"},"tree":{"type":"string"},` + gatesSchema + `}}}}`,
		},
		{
			Name: "tag", Help: "sign the version's tag on trunk, push it, make its page", Effect: iskra.Destructive, NoTool: true, Run: runReleaseTag,
			Long: "A tag that is pushed cannot be taken back.\n" + approval,
			Args: []iskra.Arg{versionArg}, Output: tagSchema,
			Exits: exits("all of it is done", "refused, or not all of it: what is done, and how to go on, is told"),
		},
		{
			Name: "page", Help: "make the page on GitHub of a version that is out, where tag could not", Effect: iskra.Destructive, NoTool: true, Run: runReleasePage,
			Long: "GitHub freezes a release with its page.\n" + approval,
			Args: []iskra.Arg{versionArg}, Output: tagSchema,
			Exits: exits("it is there", "refused, or not made"),
		},
		{
			Name: "verify", Help: "is what everybody gets what we made", Effect: iskra.Read, Run: runReleaseVerify,
			Long: "It asks Go's module proxy from which commit the version came, and Go's checksum log for its\n" +
				"hash, which it holds to the hash of our own tag; then it builds and runs the program of\n" +
				"roads.json as a stranger would. For a module that is not public it refuses, and asks neither.\n",
			Args:  []iskra.Arg{versionArg},
			Exits: exits("it is", "it is not, or could not be asked"),
			Output: `{"type":"object","properties":{"ok":{"type":"boolean"},` + problems + `,"release":{"type":"object","properties":{` +
				`"version":{"type":"string"},"commit":{"type":"string"},"sum":{"type":"string"},"printed":{"type":"string"}}}}}`,
		},
	},
}

func optional(a iskra.Arg, help string) iskra.Arg {
	a.Optional, a.Help = true, help
	return a
}

// releasing runs one part of a release and tells of it: as JSON, or as what words says, with the problems after it.
func releasing[T any](c *iskra.Ctx, do func(release.Repo, changes.Version) (T, release.Problems), words func(T, bool) string) int {
	root, conf, ok := settings(c)
	if !ok {
		return 1
	}
	v, _ := changes.ParseVersion(releaseLine.version) // the table has looked at it; "" is prepare's and status's
	t, ps := do(release.Repo{Root: root, Conf: conf, Say: c.ErrOut, Public: world}, v)
	how := "refused"
	if t, ok := any(t).(release.Tagged); ok && t.Done > 0 {
		how = "NOT finished"
	}
	return answers(c, "release", releaseLine.version, how, t, ps, words)
}

// answers tells what a command did, called what in JSON, and the problems it met; how is what they made of it.
func answers[T any](c *iskra.Ctx, what, name, how string, t T, ps []grammar.Problem, words func(T, bool) string) int {
	if c.Mode() == iskra.JSON {
		type problem struct {
			Line int    `json:"line"`
			What string `json:"what"`
			Fix  string `json:"fix"`
		}
		all := make([]problem, len(ps))
		for i, p := range ps {
			all[i] = problem(p)
		}
		b, err := json.Marshal(map[string]any{"ok": len(ps) == 0, "problems": all, what: t}, jsontext.AllowInvalidUTF8(true), json.Deterministic(true)) // a file's name or a program's words may be any bytes
		if err != nil {
			return fail(c, "input", err, "without --json")
		}
		c.Out.Write(append(b, '\n'))
	} else {
		fmt.Fprint(c.Out, safe(words(t, len(ps) == 0)))
		if len(ps) > 0 {
			tell(c, how, name, ps)
		}
	}
	if len(ps) > 0 {
		return 1
	}
	return 0
}

func gateWords(b *strings.Builder, all []release.GateState) {
	for _, g := range all {
		switch {
		case g.Done:
			fmt.Fprintf(b, "  %s: passed for this code\n", g.Name)
		case g.Why != "":
			fmt.Fprintf(b, "  %s: %s\n", g.Name, g.Why)
		default:
			fmt.Fprintf(b, "  %s: to be run: %s\n", g.Name, strings.Join(g.Left, ", "))
		}
		if len(g.Not) > 0 {
			fmt.Fprintf(b, "  %s: NOT run here, this system does not build them: %s\n", g.Name, strings.Join(g.Not, ", "))
		}
	}
}

func runReleaseStatus(c *iskra.Ctx) int {
	return releasing(c, func(r release.Repo, _ changes.Version) (release.Status, release.Problems) { return r.Status() },
		func(s release.Status, _ bool) string {
			var b strings.Builder
			switch s.State {
			case "nothing":
				b.WriteString("nothing to release: no changeset says more than none\n")
			case "changes":
				fmt.Fprintf(&b, "%s, if it were prepared now (roads release prepare):\n\n%s\n", s.Version, s.Section)
			case "prepared":
				fmt.Fprintf(&b, "%s is prepared, and has no tag here (roads release check %s, then tag):\n\n%s\n", s.Version, s.Version, s.Section)
			}
			if s.Code != "" {
				fmt.Fprintf(&b, "code: %s\n", s.Code)
			}
			gateWords(&b, s.Gates)
			return b.String()
		})
}

func runReleasePrepare(c *iskra.Ctx) int {
	return releasing(c, func(r release.Repo, _ changes.Version) (release.Prepared, release.Problems) {
		return r.Prepare(releaseLine.version, releaseLine.dryRun)
	}, func(p release.Prepared, good bool) string {
		switch {
		case !good:
			return ""
		case p.Done:
			return fmt.Sprintf("%s is on %s, in %s\nRead its CHANGELOG.md: no tool checks the words. Then, there: roads release check %s\n", p.Version, p.Branch, p.Dir, p.Version)
		}
		return fmt.Sprintf("nothing made. It would be %s, on %s, in %s:\n\n%s", p.Version, p.Branch, p.Dir, p.Section)
	})
}

func runReleaseCheck(c *iskra.Ctx) int {
	return releasing(c, release.Repo.Check, func(k release.Checked, good bool) string {
		var b strings.Builder
		gateWords(&b, k.Gates)
		if good {
			fmt.Fprintf(&b, "%s is remembered as checked, for exactly this tree. It lands squashed on trunk, which keeps the tree; then roads release tag %s\n", k.Version, k.Version)
		}
		return b.String()
	})
}

func tagWords(t release.Tagged, _ bool) string {
	var b strings.Builder
	for i, s := range t.Steps {
		mark := "would "
		if i < t.Done {
			mark = "done: "
		} else if t.Done > 0 {
			mark = "NOT seen done: "
		}
		b.WriteString(mark + s + "\n")
	}
	if t.Page != "" {
		b.WriteString(t.Page + "\n")
	}
	if t.Done > 0 && t.Done == len(t.Steps) {
		if t.Page == "" { // a private repository's: verify asks the world, which knows nothing of it
			fmt.Fprintf(&b, "That is the whole release. Who may read the repository checks it so: %s\n", release.ByHand(t.Version))
		} else {
			fmt.Fprintf(&b, "Now: roads release verify %s\n", t.Version)
		}
	}
	return b.String()
}

func runReleaseTag(c *iskra.Ctx) int  { return releasing(c, release.Repo.Tag, tagWords) }
func runReleasePage(c *iskra.Ctx) int { return releasing(c, release.Repo.Page, tagWords) }

func runReleaseVerify(c *iskra.Ctx) int {
	return releasing(c, release.Repo.Verify, func(v release.Verified, good bool) string {
		if !good {
			return ""
		}
		return fmt.Sprintf("%s comes from our commit %s\n  its hash in Go's checksum log is that of our own tag: %s\n  a stranger's program prints: %s\n", v.Version, v.Commit, v.Sum, v.Printed)
	})
}
