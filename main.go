// Roads holds the rules every develroads repository follows, and runs them: the commit's message, the branch's name, the changesets, the
// papers. What a repository says of itself is in its roads.json (docs/roads-json.md); why the rules are as they are is in docs/design.md.
package main

import (
	"os"

	"github.com/develroads/iskra"
)

// The line's answers.
var (
	asJSON bool
	commit struct {
		file        string
		contributor bool
	}
	branch struct{ name string }
	change = struct {
		kind             string
		text             []string
		breaking, dryRun bool
	}{text: []string{iskra.MaxPos - 2: ""}} // the room iskra has for a line's words, the kind among them
	changesBase string
)

const problems = `"problems":{"type":"array","items":{"type":"object","properties":{"line":{"type":"integer","description":"0: of no line"},"what":{"type":"string"},"fix":{"type":"string"}}}}`

var root = iskra.Cmd{
	Name: "roads", Help: "the rules every develroads repository follows, and what holds them",
	Long: "It reads roads.json at the repository's top, and is run from anywhere below it.\n",
	Flags: []iskra.Flag{
		{Name: "json", Bool: &asJSON, Inherit: true, Role: iskra.RoleJSON, Help: "one JSON value on stdout"},
	},
	OnError: refused,
	Faults: []iskra.Fault{
		{Code: "settings", Means: "roads.json is missing, or something in it is wrong"},
		{Code: "input", Means: "what was given cannot be read, or cannot be taken"},
		{Code: "git", Means: "git could not say what was asked"},
		{Code: "docs", Means: "there is nothing to check"},
	},
	Subs: []*iskra.Cmd{
		{
			Name: "commit", Help: "hold a commit's message to our grammar", Effect: iskra.Read, Run: runCommit,
			Long: "For git's commit-msg hook. All that is wrong is told at once, each with what to do about it.\n" +
				"A merge, a revert and a fixup pass by the subjects git writes; a merge and a fixup never on trunk.\n",
			Flags: []iskra.Flag{{Name: "contributor", Bool: &commit.contributor,
				Help: "a contributor's: who or what helped may be named (or ROADS_CONTRIBUTOR=1)"}},
			Args:     []iskra.Arg{{Name: "file", Str: &commit.file, Help: "the message's file, or - for standard input"}},
			Exits:    []iskra.Exit{{Code: 0, Means: "it is good, and nothing is said"}, {Code: 1, Means: "refused, or it could not be checked"}, {Code: 2, Means: "usage"}},
			Examples: []iskra.Example{{Line: "commit .git/COMMIT_EDITMSG", Help: "as the hook does"}},
			Output:   `{"type":"object","properties":{"ok":{"type":"boolean"},"subject":{"type":"string"},` + problems + `}}`,
		},
		{
			Name: "branch", Help: "hold a branch's name to our grammar", Effect: iskra.Read, Run: runBranch,
			Args:     []iskra.Arg{{Name: "name", Str: &branch.name, Optional: true, Help: "the name; without one, the branch that is checked out"}},
			Exits:    []iskra.Exit{{Code: 0, Means: "it is good, or trunk, or there is none"}, {Code: 1, Means: "refused, or it could not be checked"}, {Code: 2, Means: "usage"}},
			Examples: []iskra.Example{{Line: "branch feat/ui/0005-flex-grid", Help: "before it is made"}},
			Output:   `{"type":"object","properties":{"ok":{"type":"boolean"},"branch":{"type":"string"},` + problems + `}}`,
		},
		{
			Name: "change", Help: "add a changeset: what a user of the library notices", Effect: iskra.Write, Run: runChange,
			Long: "It becomes a line of the changelog, and decides the next version. none is for what nobody can\n" +
				"notice: its text says why, and is not printed.\n",
			Flags: []iskra.Flag{
				{Name: "breaking", Bool: &change.breaking, Help: "a program that uses it must change, or behaves otherwise"},
				{Name: "dry-run", Bool: &change.dryRun, Role: iskra.RolePlan, Help: "show it, write nothing"},
			},
			Args: []iskra.Arg{
				{Name: "kind", Str: &change.kind, Enum: []string{"added", "changed", "deprecated", "removed", "fixed", "security", "none"},
					Why: "one of added, changed, deprecated, removed, fixed, security, none", Help: "what kind of change"},
				{Name: "text", List: &change.text, Help: "what they can do now, or what no longer happens to them, in quotes"},
			},
			Exits:    []iskra.Exit{{Code: 0, Means: "written"}, {Code: 1, Means: "the text cannot be printed, or not written"}, {Code: 2, Means: "usage"}},
			Examples: []iskra.Example{{Line: "change fixed 'A key typed while a dialog closes is no longer lost.'"}},
			Output:   `{"type":"object","properties":{"file":{"type":"string"},"written":{"type":"boolean"}}}`,
		},
		{
			Name: "changes", Help: "is there a changeset where the library changed, and are all readable", Effect: iskra.Read, Run: runChanges,
			Flags:  []iskra.Flag{{Name: "base", Str: &changesBase, Default: "trunk", Value: "<branch>", Help: "the branch it is to land on"}},
			Exits:  []iskra.Exit{{Code: 0, Means: "yes"}, {Code: 1, Means: "no, or it could not be checked"}, {Code: 2, Means: "usage"}},
			Output: `{"type":"object","properties":{"ok":{"type":"boolean"},"unreleased":{"type":"integer"},"missing":{"type":"array","items":{"type":"string"},"description":"files of the library changed without a changeset"}}}`,
		},
		{
			Name: "docs", Help: "check the links of the pages, and the form of specs and investigations", Effect: iskra.Read, Run: runDocs,
			Long: "Papers stand in docs/specs and docs/research, or in a repository without a go.mod: there each\n" +
				"directory at the top is a project's, with specs/ and research/ that count from 0001.\n" +
				"No roads.json is needed.\n",
			Exits:  []iskra.Exit{{Code: 0, Means: "nothing is wrong"}, {Code: 1, Means: "something is, or there is nothing to check"}, {Code: 2, Means: "usage"}},
			Output: `{"type":"object","properties":{"ok":{"type":"boolean"},"papers":{"type":"integer"},"pages":{"type":"integer","description":"the others, of which the links alone are read"},"findings":{"type":"array","items":{"type":"object","properties":{"file":{"type":"string"},"line":{"type":"integer"},"what":{"type":"string"},"fix":{"type":"string"}}}}}}`,
		},
		&landCmd,
		&releaseCmd,
		&initCmd,
		&syncCmd,
		&publicCmd,
		&iskra.CompletionCmd,
	},
}

var line iskra.Ctx

func main() {
	os.Exit(iskra.Main(&root, os.Args[1:], &line))
}
