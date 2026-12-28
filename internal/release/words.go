package release

import (
	"os"
	"slices"
	"strings"

	"github.com/develroads/roads/internal/config"
	"github.com/develroads/roads/internal/git"
	"github.com/develroads/roads/internal/grammar"
	"github.com/develroads/roads/internal/text"
)

// wording gives the commit its author and its message: the branch's one commit's own, or a draft of several, with the footers of all and the
// credits of who is not of this house, whose addresses are ours. A message that is given is held to the same.
func wording(ps *Problems, s *squashed, steps []step, ours map[string]bool, branch, text string, conf config.Config, papers bool) {
	var credits []string
	add := func(line string) {
		if !slices.ContainsFunc(credits, func(c string) bool { return strings.EqualFold(c, line) }) {
			credits = append(credits, line)
		}
	}
	last := steps[len(steps)-1]
	s.name, s.mail, s.when = last.name, last.mail, last.when
	theirs := false
	var others []step
	for _, one := range steps {
		if ours[strings.ToLower(one.mail)] {
			continue // our own commits name nobody
		}
		if !theirs { // it is the contributor's, whoever mended it since
			theirs, s.name, s.mail = true, one.name, one.mail
		} else if !strings.EqualFold(one.mail, s.mail) {
			others = append(others, one)
		}
		for _, c := range one.m.Credits {
			add(c)
		}
	}
	for _, one := range others {
		if !slices.ContainsFunc(credits, func(c string) bool { return strings.Contains(strings.ToLower(c), "<"+strings.ToLower(one.mail)+">") }) {
			add("Co-authored-by: " + one.name + " <" + one.mail + ">")
		}
	}

	var foot []string // of all, each once
	for _, one := range steps {
		for _, f := range one.m.Footers {
			if ref := reference(f); ref != "" {
				f = ref
			}
			if !slices.Contains(foot, f) && !slices.Contains(one.m.Credits, f) {
				foot = append(foot, f)
			}
		}
	}
	foot = slices.DeleteFunc(foot, func(f string) bool { // what is fixed is referred to
		n, is := strings.CutPrefix(f, "Refs: ")
		return is && slices.Contains(foot, "Fixes: "+n)
	})

	real := slices.DeleteFunc(slices.Clone(steps), func(one step) bool { return one.m.Kind == grammar.Fixup })
	s.steps = len(steps)
	switch {
	case text != "":
		s.message = text
	case len(steps) == 1:
		s.message = steps[0].text
	default:
		if len(real) == 0 {
			real = steps
		}
		s.message, s.draft = drafted(real, branch, foot, credits), true
	}
	s.message = stripped(s.message)
	if s.draft {
		return // it is judged when it is finished
	}
	m, wrong := grammar.Commit([]byte(s.message), grammar.Rules{Scopes: conf.Scopes, Papers: papers, Contributor: true})
	anew := "roads land " + quoted(branch) + " --message <file> takes another message"
	for _, p := range wrong {
		p.Fix += ". " + anew
		*ps = append(*ps, p)
	}
	if m.Kind == grammar.Merge || m.Kind == grammar.Fixup {
		ps.tell(anew, "%q is no subject for %s", m.Subject, git.Trunk)
	}
	var has []string
	for _, f := range m.Footers {
		has = append(has, or(reference(f), f))
	}
	for _, f := range foot {
		n, refs := strings.CutPrefix(f, "Refs: ")
		if !slices.Contains(has, f) && !(refs && slices.Contains(has, "Fixes: "+n)) {
			ps.tell("put it back, in the last paragraph", "a footer of the branch's commits is lost: %s", f)
		}
	}
	for _, c := range credits {
		if !slices.ContainsFunc(m.Credits, func(h string) bool { return strings.EqualFold(h, c) }) {
			ps.tell("put it back, in the last paragraph", "a contributor's credit is lost: %s", c)
		}
	}
	for _, c := range m.Credits {
		if !slices.ContainsFunc(credits, func(h string) bool { return strings.EqualFold(h, c) }) {
			ps.tell("take it out: our own commits have none, and a contributor's are kept as they wrote them", "a line that names who or what helped: %s", c)
		}
	}
}

// shows wants a name to be what it looks like, as a message has to be.
func shows(ps *Problems, whose, name, fix string) {
	if _, r, found := text.Hidden(name); found {
		ps.tell(fix, "%s: a character nobody can see: %U in %q", whose, r, name)
	}
}

// house are the addresses of this house: of who lands, and of who may sign a release.
func (r Repo) house() map[string]bool {
	all := map[string]bool{}
	if me, err := git.Run(r.Root, "var", "GIT_COMMITTER_IDENT"); err == nil {
		all[strings.ToLower(address(me))] = true
	}
	if b, err := git.Raw(r.Root, "cat-file", "blob", trunkRef+":"+signers); err == nil {
		for l := range strings.Lines(b) {
			if w := strings.Fields(l); len(w) > 0 && w[0][0] != '#' {
				for a := range strings.SplitSeq(w[0], ",") {
					all[strings.ToLower(a)] = true
				}
			}
		}
	}
	return all
}

// reference is a footer that is a reference, as we write it: Spec: 005 is Spec: 0005. "" is any other.
func reference(footer string) string {
	m, _ := grammar.Commit([]byte("x\n\n"+footer), grammar.Rules{Contributor: true})
	if len(m.Refs) != 1 {
		return ""
	}
	return m.Refs[0].String()
}

// footer is whether a line may stand among footers: any other makes prose of the whole paragraph.
func footer(line string) bool {
	m, _ := grammar.Commit([]byte("x\n\n"+line), grammar.Rules{Contributor: true})
	return len(m.Footers) > 0
}

// drafted is a message of several: the subject of the first that is what the branch says it is, what each did and why, and all footers. A credit
// that is none, such as a sentence, stands above them.
func drafted(steps []step, branch string, foot, credits []string) string {
	typ, _, _ := strings.Cut(branch, "/")
	first := max(0, slices.IndexFunc(steps, func(s step) bool { return s.m.Type == typ }))
	head := steps[first]
	subject := or(head.m.Subject, branch) // a commit may say nothing at all
	if slices.ContainsFunc(steps, func(s step) bool { return s.m.Breaks }) && head.m.Type != "" {
		before, after, _ := strings.Cut(subject, ":")
		subject = strings.TrimSuffix(before, "!") + "!:" + after
	}
	var b strings.Builder
	b.WriteString(subject + "\n")
	if body := body(head); body != "" {
		b.WriteString("\n" + body + "\n")
	}
	for i, one := range steps {
		if i == first {
			continue
		}
		b.WriteString("\n" + one.m.Subject + "\n")
		if body := body(one); body != "" {
			b.WriteString("\n" + body + "\n")
		}
	}
	foot = slices.Clone(foot)
	var said []string
	for _, c := range credits {
		if footer(c) {
			foot = append(foot, c)
		} else {
			said = append(said, c)
		}
	}
	for _, last := range [][]string{said, foot} {
		if len(last) > 0 {
			b.WriteString("\n" + strings.Join(last, "\n") + "\n")
		}
	}
	return b.String()
}

// draft keeps the draft where somebody can finish it. One that is there may be finished already, and is not written over.
func (r Repo) draft(ps *Problems, file, text string) string {
	if b, err := os.ReadFile(file); err == nil && string(b) != text {
		ps.tell("use it, or take it away for a new one", "there is a draft already, and it is another: %s", file)
		return file
	}
	ps.failed(os.WriteFile(file, []byte(text), 0o644), "see what is wrong with that file")
	return file
}

// body is what a commit says between its subject and its footers, without who is credited.
func body(one step) string {
	_, rest, _ := strings.Cut(stripped(one.text), "\n")
	parts := strings.Split(strings.TrimSpace(rest), "\n\n")
	last := len(parts) - 1
	parts[last] = strings.Join(slices.DeleteFunc(strings.Split(parts[last], "\n"), func(l string) bool { // what is no footer stays
		return slices.ContainsFunc(one.m.Footers, func(f string) bool { return strings.Contains(f, strings.TrimSpace(l)) })
	}), "\n")
	lines := strings.Split(strings.Join(parts, "\n\n"), "\n")
	return strings.TrimSpace(strings.Join(slices.DeleteFunc(lines, func(l string) bool {
		return slices.Contains(one.m.Credits, strings.TrimSpace(l))
	}), "\n"))
}

// stripped is a message as git keeps one: no blanks at the ends of lines, no two empty lines together, and one line's end at the end.
func stripped(s string) string {
	var out []string
	for l := range strings.SplitSeq(s, "\n") {
		if l = strings.TrimRight(l, " \t\r\v\f"); l != "" || len(out) > 0 && out[len(out)-1] != "" {
			out = append(out, l)
		}
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n") + "\n"
}
