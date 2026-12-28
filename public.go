package main

import (
	"encoding/json/v2"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/develroads/iskra"
	"github.com/develroads/iskra/term"

	"github.com/develroads/roads/internal/git"
	"github.com/develroads/roads/internal/public"
)

// What a test has of its own: the public repository, gitleaks, and whether a person sees what is printed to a stream.
var (
	expected = public.GitHub
	secrets  = public.Gitleaks
	seen     = func(f *os.File) bool { return term.IsTerminal(f) }
)

var publicLine struct {
	rev, from, dir, date, message string
	remote                        bool
}

const (
	hidden = "A private name is shown at a terminal alone;\nelsewhere, and in JSON, its list and line stand for it.\n"

	unseen = `"unseen":{"type":"string","description":"what a person has to look at, since no command can"}`

	findingSchema = `{"type":"object","properties":{"kind":{"type":"string"},"commit":{"type":"string"},"file":{"type":"string"},` +
		`"line":{"type":"integer","description":"0: not known"},"how":{"type":"string","description":"what hid it"},` +
		`"object":{"type":"string","description":"the hash of the content"},"list":{"type":"string","description":"the private name's list and line"},"why":{"type":"string"},"count":{"type":"integer"}}}`
	leaksSchema = `"leaks":{"type":"object","properties":{"dir":{"type":"string","description":"the repository that was looked through"},"commit":{"type":"string"},"commits":{"type":"integer"},"files":{"type":"integer"},` +
		`"tags":{"type":"integer"},"names":{"type":"integer"},"short":{"type":"integer","description":"names of this machine and its user that are too short, and were not looked for"},"linked":{"type":"boolean","description":"the private repository was asked too"},` +
		`"findings":{"type":"array","items":` + findingSchema + `}}}`
)

func revArg(help string) iskra.Arg {
	return iskra.Arg{Name: "commit", Str: &publicLine.rev, Optional: true, Help: help}
}

func publicExits(good, bad string) []iskra.Exit {
	return []iskra.Exit{{Code: 0, Means: good}, {Code: 1, Means: bad}, {Code: 2, Means: "usage"}}
}

var publicCmd = iskra.Cmd{
	Name: "public", Help: "from a private repository to a public one that tells nothing private",
	Subs: []*iskra.Cmd{
		{
			Name: "build", Help: "make the public repository: one clean commit of what may be public", Effect: iskra.Write, NoTool: true, Run: runPublicBuild,
			Long: "Run in the private repository, with nothing uncommitted. The files of the commit, without those that\n" +
				public.ExcludeFile + " names, become one commit in a new directory, by the first name in the list of public\n" +
				"addresses. With --date the same line gives the same commit. Its time is midnight in UTC, unless\n" +
				"--date gives a moment. Nothing is sent anywhere.\n",
			Flags: []iskra.Flag{
				{Name: "dir", Str: &publicLine.dir, Need: true, Value: "<directory>", Help: "where to: a new directory, outside every repository"},
				{Name: "date", Str: &publicLine.date, Value: "<date>", Help: "the commit's: 2026-12-24, or 2026-12-24T10:00:00Z; without it, today",
					Check: func(s string) bool { _, err := public.ParseDate(s); return err == nil }, Why: "a date: 2026-12-24, or 2026-12-24T10:00:00Z"},
				{Name: "message", Str: &publicLine.message, Default: "chore: begin in public", Value: "<text>", Help: "the commit's"},
			},
			Args: []iskra.Arg{{Name: "commit", Str: &publicLine.from, Help: "the private repository's commit, such as trunk"}},
			Output: `{"type":"object","properties":{"ok":{"type":"boolean"},` + problems + `,"build":{"type":"object","properties":{"from":{"type":"string"},` +
				`"commit":{"type":"string"},"tree":{"type":"string"},"author":{"type":"string"},"date":{"type":"string"},"files":{"type":"integer"},` +
				`"kept_private":{"type":"integer"},"done":{"type":"boolean"}}}}}`,
			Exits:    publicExits("it is made", "refused, and nothing is made"),
			Examples: []iskra.Example{{Line: "public build trunk --dir ../kite-public --date 2026-12-24"}},
		},
		{
			Name: "leaks", Help: "look for what may not be public, in all that a push would send", Effect: iskra.Read, NoTool: true, Run: runPublicLeaks,
			Long: "Private names, addresses, paths, hosts and secrets, in every file as every commit has it, in the\n" +
				"files' names, messages, authors and tags; also in archives, compressed, in base64, hex and escapes.\n" +
				"What cannot be read is a find too, and every picture: a person looks at it, and accepts that\n" +
				"content by its hash. docs/going-public.md says what is not seen.\n" + hidden,
			Args:   []iskra.Arg{revArg("the last commit; without it, the one that is checked out")},
			Output: `{"type":"object","properties":{"ok":{"type":"boolean"},` + problems + `,` + leaksSchema + `}}`,
			Exits:  publicExits("all was read, and nothing found", "something was found, or not all could be read"),
		},
		{
			Name: "addresses", Help: "hold every address in the history to those that may be public", Effect: iskra.Read, NoTool: true, Run: runPublicAddresses,
			Long: "Of authors, committers and who signed a tag. With --remote also of the pull requests that\n" +
				"origin has: GitHub makes a merge commit of each by itself, and its author has the account's own\n" +
				"address, unless the account hides that. Whether it does cannot be seen from here:\n" +
				"docs/going-public.md says where a person looks.\n",
			Flags: []iskra.Flag{{Name: "remote", Bool: &publicLine.remote, Help: "ask origin too: the commits of its pull requests"}},
			Args:  []iskra.Arg{revArg("the last commit, with the tags on what is below it; without it, all branches and tags")},
			Output: `{"type":"object","properties":{"ok":{"type":"boolean"},` + problems + `,"addresses":{"type":"array","items":{"type":"object","properties":{` +
				`"address":{"type":"string","description":"empty: it may not be public"},"count":{"type":"integer"},"first":{"type":"string"},"public":{"type":"boolean"}}}},` + unseen + `}}`,
			Exits: publicExits("all may be public", "one may not, or there is no commit"),
		},
		{
			Name: "push", Help: "send trunk to the public repository, once nothing private is in it", Effect: iskra.Destructive, NoTool: true, Run: runPublicPush,
			Long: "What was public cannot be taken back. It looks for leaks and at the addresses itself, for this\n" +
				"very commit, wants origin to be the module's repository with nothing unknown in it, and shows\n" +
				"all it will do first. Without " + public.Approved + "=<the commit's first 12 characters>\n" +
				"it does nothing more. That variable stops accidents and is no approval: the approval is the\n" +
				"maintainer's own word for this push, asked for each time.\n",
			Output: `{"type":"object","properties":{"ok":{"type":"boolean"},` + problems + `,"push":{"type":"object","properties":{"commit":{"type":"string"},` +
				`"remote":{"type":"string"},"steps":{"type":"array","items":{"type":"string"}},"done":{"type":"boolean"},"new_commits":{"type":"integer"},` + leaksSchema + `}},` + unseen + `}}`,
			Exits: publicExits("it is there, and that was asked", "refused, or not known to be there"),
		},
	},
}

// publishing runs one step and tells of it: as JSON under the name what, or as what words says, with the problems after it.
func publishing[T any](c *iskra.Ctx, what string, do func(public.Repo) (T, public.Problems, bool), words func(T) string) int {
	root, conf, ok := settings(c)
	if !ok {
		return 1
	}
	t, ps, good := do(public.Repo{Root: root, Conf: conf, Secrets: secrets, Expected: expected, Shown: !private(c), Told: c.Mode() != iskra.JSON && seen(os.Stderr)})
	code := 0
	if len(ps) > 0 || !good {
		code = 1
	}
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
		is := map[string]any{"ok": code == 0, "problems": all, what: t}
		if what == "addresses" || what == "push" {
			is["unseen"] = public.Unseen
		}
		b, err := json.Marshal(is, json.Deterministic(true))
		if err != nil {
			return fail(c, "input", err, "without --json")
		}
		c.Out.Write(append(b, '\n'))
		return code
	}
	fmt.Fprint(c.Out, safe(words(t)))
	if len(ps) > 0 {
		answer(c, what, "", ps)
	}
	return code
}

// private is whether what was found has to be kept from who reads the output. What is wrong goes to the other stream, which is asked by itself.
func private(c *iskra.Ctx) bool { return c.Mode() == iskra.JSON || !seen(os.Stdout) }

func or(s, none string) string {
	if s == "" {
		return none
	}
	return s
}

func runPublicBuild(c *iskra.Ctx) int {
	date := time.Now().UTC().Truncate(24 * time.Hour) // the time of day, and its zone, would tell when and where somebody works
	if publicLine.date != "" {
		date, _ = public.ParseDate(publicLine.date) // the table has looked at it
	}
	return publishing(c, "build", func(r public.Repo) (public.Built, public.Problems, bool) {
		b, ps := r.Build(public.Order{From: publicLine.from, Dir: publicLine.dir, Date: date, Message: publicLine.message})
		return b, ps, true
	}, func(b public.Built) string {
		if !b.Done {
			return ""
		}
		var s strings.Builder
		fmt.Fprintf(&s, "%s, of the private %s: %d files, by %s, %s\n", b.Commit, b.From[:12], b.Files, b.Author, b.Date)
		if private(c) {
			fmt.Fprintf(&s, "%d files stay private\n", b.Kept)
		} else {
			fmt.Fprintf(&s, "%d files stay private: %s\n", b.Kept, strings.Join(b.Left, ", "))
		}
		s.WriteString("Nobody has looked through it yet. There: roads public leaks, and roads public addresses\n")
		return s.String()
	})
}

func runPublicLeaks(c *iskra.Ctx) int {
	return publishing(c, "leaks", func(r public.Repo) (public.Looked, public.Problems, bool) {
		l, ps := r.Leaks(or(publicLine.rev, "HEAD"))
		return l, ps, len(l.Findings) == 0
	}, lookedWords)
}

func lookedWords(l public.Looked) string {
	var s strings.Builder
	for _, f := range l.Findings {
		fmt.Fprintf(&s, "%s: %s", f.Kind, strings.ReplaceAll(f.File, "\n", "?"))
		if f.Line > 0 {
			fmt.Fprintf(&s, ":%d", f.Line)
		}
		if f.Text != "" {
			fmt.Fprintf(&s, ": %s", strings.Join(strings.Fields(f.Text), "_"))
		}
		if f.Count > 1 {
			fmt.Fprintf(&s, " x%d", f.Count)
		}
		s.WriteString("\n    " + f.Why)
		if f.Unread() {
			s.WriteString(", " + f.Object)
		}
		for _, more := range []string{f.List, f.How} {
			if more != "" {
				s.WriteString(", " + more)
			}
		}
		if f.Commit != "" && !strings.HasPrefix(f.File, "commit ") {
			s.WriteString(", in " + f.Commit[:12])
		}
		s.WriteByte('\n')
	}
	if l.Files > 0 {
		fmt.Fprintf(&s, "leaks: %d commits, %d files, %d tags, %d private names looked for: %d finds, in %s\n", l.Commits, l.Files, l.Tags, l.Names, len(l.Findings), or(l.Dir, "a directory whose name is private"))
		s.WriteString(shortWords(l))
		if !l.Linked {
			s.WriteString("Of which private repository this is the public one is not known: what stays there was not looked for\n")
		}
	}
	return s.String()
}

func shortWords(l public.Looked) string {
	if l.Short == 0 {
		return ""
	}
	return fmt.Sprintf("NOT looked for: %d names of this machine or its user, too short to be told from a part of other words. Put each into names.txt as =name: it is found as a word of its own then\n", l.Short)
}

func runPublicAddresses(c *iskra.Ctx) int {
	return publishing(c, "addresses", func(r public.Repo) ([]public.Addressed, public.Problems, bool) {
		all, ps := r.Addresses(publicLine.rev)
		if publicLine.remote {
			if c.Mode() != iskra.JSON {
				fmt.Fprintln(c.ErrOut, "== this asks origin")
			}
			more, ps2 := r.Pulls()
			all, ps = append(all, more...), append(ps, ps2...)
		}
		return all, ps, true
	}, func(all []public.Addressed) string {
		var s strings.Builder
		for _, a := range all {
			may := "may be public"
			if !a.Public {
				may = "may NOT be public"
			}
			fmt.Fprintf(&s, "%s: %s, %d times, first in %s\n", or(a.Address, "(not shown)"), may, a.Count, a.First)
		}
		if !publicLine.remote {
			s.WriteString("Origin's pull requests were not asked: --remote does\n")
		}
		return s.String() + public.Unseen + "\n"
	})
}

func pushWords(p public.Pushed) string {
	var s strings.Builder
	for _, step := range p.Steps {
		s.WriteString("would " + step + "\n")
	}
	return s.String() + shortWords(p.Looked) + public.Unseen + "\n"
}

func runPublicPush(c *iskra.Ctx) int {
	return publishing(c, "push", func(r public.Repo) (public.Pushed, public.Problems, bool) {
		p, ps := r.Push(func(p public.Pushed) {
			if c.Mode() != iskra.JSON {
				fmt.Fprint(c.Out, safe(pushWords(p)))
			}
		})
		return p, ps, true
	}, func(p public.Pushed) string {
		if p.Done {
			return "done: " + p.Remote + " has " + p.Commit + " as " + git.Trunk + "\n"
		}
		return ""
	})
}
