package main

import (
	"fmt"
	"runtime/debug"
	"strings"

	"github.com/develroads/iskra"

	"github.com/develroads/roads/internal/grammar"
	"github.com/develroads/roads/internal/setup"
)

var setupLine = struct {
	module, roads string
	take          []string
	dryRun        bool
}{take: []string{31: ""}}

const setupSchema = `{"type":"object","properties":{"ok":{"type":"boolean"},` + problems + `,"files":{"type":"object","properties":{` +
	`"root":{"type":"string"},"changes":{"type":"array","items":{"type":"object","properties":{"file":{"type":"string"},` +
	`"what":{"enum":["new","update","taken","own","gone","same"],"description":"own: the repository's, not touched; gone: taken away there"},"diff":{"type":"string"}}}},` +
	`"written":{"type":"boolean"},"notes":{"type":"array","items":{"type":"string"}}}}}}`

var initCmd = iskra.Cmd{
	Name: "init", Help: "write what is the same in every repository of ours", Effect: iskra.Write, Run: func(c *iskra.Ctx) int { return runSetup(c, false) },
	Long: "roads.json, the hooks, roads itself pinned in tools/roads, .changes, the folders of docs,\n" +
		"CONTRIBUTING, SECURITY, the forms and the workflows for GitHub: in an empty folder, a new\n" +
		"repository or an old one. What is there and differs is shown and left as it is, unless --take\n" +
		"names it. It writes files and nothing else: no hook is installed, nothing is committed or sent.\n",
	Flags: []iskra.Flag{
		{Name: "roads", Str: &setupLine.roads, Value: "<version>", Help: "the version of roads to pin; without it, this one's"},
		{Name: "take", List: &setupLine.take, Value: "<file>", Help: "roads's text in place of a committed one"},
		{Name: "dry-run", Bool: &setupLine.dryRun, Role: iskra.RolePlan, Help: "show it, write nothing"},
	},
	Args:     []iskra.Arg{{Name: "module", Str: &setupLine.module, Optional: true, Help: "the Go module, where neither roads.json nor go.mod names one"}},
	Exits:    exits("written, or shown", "something is in the way, and nothing is written"),
	Examples: []iskra.Example{{Line: "init github.com/develroads/x --roads v0.1.0", Help: "in an empty folder"}},
	Output:   setupSchema,
}

var syncCmd = iskra.Cmd{
	Name: "sync", Help: "bring what roads wrote up to date", Effect: iskra.Write, Run: func(c *iskra.Ctx) int { return runSetup(c, true) },
	Long: "It shows what will change, and then changes it. tools/roads/written has the hash of each file as\n" +
		"roads wrote it: a file with another one was changed here, and stays as it is; one that is gone\n" +
		"stays away.\n" +
		"What stands below the line in CONTRIBUTING.md and SECURITY.md is the repository's own.\n",
	Flags:  []iskra.Flag{{Name: "dry-run", Bool: &setupLine.dryRun, Role: iskra.RolePlan, Help: "show it, write nothing; exit 1 where something would change"}},
	Exits:  exits("up to date", "something is in the way, or --dry-run found what would change"),
	Output: setupSchema,
}

func runSetup(c *iskra.Ctx, sync bool) int {
	ask := setup.Ask{Sync: sync, Dry: setupLine.dryRun, Say: c.ErrOut}
	if !sync {
		ask.Module, ask.Roads, ask.Take = setupLine.module, setupLine.roads, setupLine.take
	}
	if b, ok := debug.ReadBuildInfo(); ok && ask.Roads == "" {
		ask.Roads = b.Main.Version
	}
	words := func(d setup.Done, _ bool) string {
		var b strings.Builder
		for _, f := range d.Changes {
			switch f.What {
			case "same":
				continue
			case "own", "gone":
				fmt.Fprintf(&b, "  %s: %s\n", f.File, f.Why())
			default:
				fmt.Fprintf(&b, "%s: %s\n", f.What, f.File)
			}
			b.WriteString(f.Diff)
		}
		return b.String()
	}
	d, ps := setup.Run(".", ask, func(d setup.Done) {
		if c.Mode() != iskra.JSON {
			fmt.Fprint(c.Out, safe(words(d, true)))
		}
	})
	all := make([]grammar.Problem, len(ps))
	copy(all, ps)
	code := answers(c, "files", "", "nothing written", d, all, func(d setup.Done, good bool) string {
		if !good {
			return ""
		}
		s := "written\n"
		switch {
		case !d.Drifted():
			s = "nothing to write: all is as roads has it, or the repository's own\n"
		case !d.Written:
			s = "nothing written\n"
		}
		for _, n := range d.Notes {
			s += "  " + n + "\n"
		}
		return s
	})
	if code == 0 && sync && setupLine.dryRun && d.Drifted() {
		return 1
	}
	return code
}
