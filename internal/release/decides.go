package release

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/develroads/roads/internal/config"
	"github.com/develroads/roads/internal/git"
)

var (
	wordRE = regexp.MustCompile(`[A-Za-z0-9_.@%+/-]+`)
	runsRE = regexp.MustCompile(`\bgo\b.*\b(run|build\b.*[\s"']-o)[\s"',]`)
	fromRE = regexp.MustCompile(`[\s"']-C[\s"',]+([^\s"',]+)`)
)

// decides are the files that differ between two commits and that the gates are made of, as either commit has them: the settings, moon's and
// proto's, the hooks, GitHub's workflows, and what one of these names, be it a script, a list or a program that go runs, and what that names.
// It is found by words, and is for a person to read: what a program reads by a name that it makes up is not found.
func (r Repo) decides(base, commit string) ([]string, error) {
	changed, err := git.List(r.Root, "diff", "-z", "--name-only", "--no-renames", "--no-ext-diff", base, commit)
	if err != nil {
		return nil, err
	}
	is := map[string]bool{}
	for _, at := range []string{base, commit} {
		list, err := git.List(r.Root, "ls-tree", "-r", "-z", "--full-tree", "--format=%(objecttype) %(objectname) %(path)", at)
		if err != nil {
			return nil, err
		}
		blobs, below := map[string]string{}, map[string][]string{} // by name, and the names in each directory
		var next []string
		for _, l := range list {
			l, file := strings.CutPrefix(l, "blob ")
			id, name, _ := strings.Cut(l, " ")
			if !file { // another repository's commit
				continue
			}
			blobs[name] = id
			below[path.Dir(name)] = append(below[path.Dir(name)], name)
			if name == config.Name || path.Base(name) == "moon.yml" || path.Base(name) == ".prototools" ||
				strings.HasPrefix(name, ".moon/") || strings.HasPrefix(name, ".githooks/") || strings.HasPrefix(name, ".github/workflows/") {
				next = append(next, name)
			}
		}
		seen := map[string]bool{}
		for len(next) > 0 {
			name := next[0]
			if next = next[1:]; seen[name] {
				continue
			}
			seen[name], is[name] = true, true
			text, err := git.Raw(r.Root, "cat-file", "blob", blobs[name])
			if err != nil {
				return nil, err
			}
			for _, one := range named(name, text) {
				if blobs[one] != "" && path.Ext(one) != ".md" && one != "go.mod" && one != "go.sum" { // the last two are the library's, and papers decide nothing
					next = append(next, one)
				}
			}
			for _, dir := range programs(name, text) {
				for _, one := range below[dir] {
					if strings.HasSuffix(one, ".go") && !strings.HasSuffix(one, "_test.go") {
						next = append(next, one)
					}
				}
			}
		}
	}
	return slices.DeleteFunc(changed, func(f string) bool { return !is[f] }), nil
}

// named are the names that a file's text may mean, from the top and from where the file is.
func named(file, text string) (all []string) {
	for _, at := range wordRE.FindAllStringIndex(text, -1) {
		w := text[at[0]:at[1]]
		if at[0] > 0 && text[at[0]-1] == '$' { // $top/scripts/x
			_, w, _ = strings.Cut(w, "/")
		}
		if w = strings.TrimLeft(w, "/"); w != "" {
			all = append(all, path.Clean(w), path.Join(path.Dir(file), w))
		}
	}
	return all
}

// programs are the directories of what go runs, or builds to be run, in a file's lines. The top is none: there is the library.
func programs(file, text string) (all []string) {
	for l := range strings.Lines(text) {
		if !runsRE.MatchString(l) {
			continue
		}
		from := ""
		if m := fromRE.FindStringSubmatch(l); m != nil {
			from = m[1]
		}
		for _, w := range wordRE.FindAllString(l, -1) {
			for _, dir := range []string{path.Join(from, w), path.Join(path.Dir(file), from, w)} {
				if dir != "." {
					all = append(all, dir)
				}
			}
		}
	}
	return all
}
