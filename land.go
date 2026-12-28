package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/develroads/iskra"

	"github.com/develroads/roads/internal/release"
)

var landLine struct{ branch, message, limit string }

var landCmd = iskra.Cmd{
	Name: "land", Help: "bring a reviewed branch into trunk, as one commit that has passed", Effect: iskra.Destructive, NoTool: true, Run: runLand,
	Long: "The commit is made on top of trunk, apart from every checkout, and the gates that \"land\" in\n" +
		"roads.json names run on it. Where there is an origin it then goes to origin's land/<branch>, and\n" +
		"GitHub has to be green on it. Only then does trunk move, to that very commit; the branch and its\n" +
		"worktree go, if nothing is in them that has not landed.\n" +
		"\nWithout ROADS_MERGE_APPROVED=1 it stops when the gates have passed: nothing leaves, and trunk\n" +
		"stays. They are not run again. That variable stops accidents and is no approval.\n",
	Flags: []iskra.Flag{
		{Name: "message", Str: &landLine.message, Value: "<file>", Help: "the commit's message, or - for standard input; without it, the branch's own"},
		{Name: "limit", Str: &landLine.limit, Default: "2h", Value: "<time>", Help: "how long the gates may take, and GitHub after them",
			Why: "a time such as 90m", Check: func(s string) bool { d, err := time.ParseDuration(s); return err == nil && d >= time.Second }},
	},
	Args:  []iskra.Arg{{Name: "branch", Str: &landLine.branch, Optional: true, Help: "without one, the branch that is checked out"}},
	Exits: exits("it has landed", "it has not, or not everywhere: what is in the way, and how to go on, is told"),
	Examples: []iskra.Example{
		{Line: "land feat/ui/0005-flex-grid", Help: "the gates, and what it would do"},
		{Line: "land feat/ui/0005-flex-grid --message draft.txt", Help: "the finished message of several commits"},
	},
	Output: `{"type":"object","properties":{"ok":{"type":"boolean"},` + problems + `,"land":{"type":"object","properties":{` +
		`"branch":{"type":"string"},"tip":{"type":"string"},"commit":{"type":"string"},"message":{"type":"string"},` +
		`"draft":{"type":"string","description":"the file with a message to be finished"},"log":{"type":"string","description":"what the gates print"},` + gatesSchema +
		`,"there":{"type":"boolean","description":"origin's trunk has it"},"landed":{"type":"boolean","description":"trunk here has it"},"removed":{"type":"boolean","description":"the branch and its worktree"},"notes":{"type":"array","items":{"type":"string"}}}}}}`,
}

func runLand(c *iskra.Ctx) int {
	root, conf, ok := settings(c)
	if !ok {
		return 1
	}
	l := release.Landing{Branch: landLine.branch}
	l.Limit, _ = time.ParseDuration(landLine.limit) // the table has looked at it
	if landLine.message != "" {
		b, err := message(landLine.message)
		if err == nil && strings.TrimSpace(string(b)) == "" {
			err = fmt.Errorf("%s holds no message", landLine.message)
		}
		if err != nil {
			return fail(c, "input", err, "roads land <branch> --message <file>, or - for standard input")
		}
		l.Message = string(b)
	}
	d, ps := release.Repo{Root: root, Conf: conf, Say: c.ErrOut, Public: world}.Land(l)
	how := "NOT landed"
	if d.Landed {
		how = "landed, and NOT finished"
	} else if d.There {
		how = "landed at origin, and NOT here"
	}
	return answers(c, "land", d.Branch, how, d, ps, func(d release.Landed, good bool) string {
		var b strings.Builder
		if d.Draft != "" {
			fmt.Fprintf(&b, "%s:\n\n%s\n", d.Draft, d.Message)
		}
		gateWords(&b, d.Gates)
		if d.Landed {
			subject, _, _ := strings.Cut(d.Message, "\n")
			fmt.Fprintf(&b, "%s is on trunk as %.12s: %s\n", d.Branch, d.Commit, subject)
		}
		if d.Removed {
			fmt.Fprintf(&b, "the branch is gone; its own commits end in %s\n", d.Tip)
		}
		for _, n := range d.Notes {
			b.WriteString("  " + n + "\n")
		}
		return b.String()
	})
}
