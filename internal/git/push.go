package git

import (
	"errors"
	"fmt"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
)

// led are the settings and places that git takes from its environment. GIT_CONFIG_GLOBAL and GIT_CONFIG_SYSTEM only name files, which are read.
var led = []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
	"GIT_NAMESPACE", "GIT_PREFIX", "GIT_GRAFT_FILE", "GIT_SHALLOW_FILE", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE", "GIT_PUSH_OPTION_COUNT",
	"GIT_CONFIG", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT"}

// Led is whether a git around this command, or its shell, leads every git below it by the variable k: a hook's git sets some of them.
func Led(k string) bool {
	return slices.Contains(led, k) || strings.HasPrefix(k, "GIT_CONFIG_KEY_") || strings.HasPrefix(k, "GIT_CONFIG_VALUE_")
}

// Unled is env without all that.
func Unled(env []string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(e string) bool {
		k, _, _ := strings.Cut(e, "=")
		return Led(k)
	})
}

// Crooked is a setting that leads what is for an address elsewhere, or adds to it.
type Crooked struct{ Key, Value string }

func (c *Crooked) Error() string {
	return "git is set to lead what is for this address elsewhere: " + c.Key
}

// Fix is what to do about it.
func (c *Crooked) Fix() string {
	return "git config --show-origin --get-all '" + c.Key + "' says where it is set: take it away"
}

// Straight wants url to be only an address, once git's rules have made it of a remote's: git takes an address for the name of a remote too, and
// applies its rules (insteadOf, pushInsteadOf) once more.
func Straight(root, url string) error {
	set, err := ask(Unled(os.Environ()), root, "config", "-z", "--list")
	if err != nil {
		return err
	}
	for kv := range strings.SplitSeq(set, "\x00") {
		k, value, _ := strings.Cut(kv, "\n")
		if strings.HasPrefix(k, "remote."+url+".") || strings.HasPrefix(k, "url.") && strings.HasPrefix(url, value) { // the empty value fits all
			return &Crooked{k, value}
		}
	}
	return nil
}

// Push is the only push there is, for a release and for a public repository (TestOnePush). It sends refs, each FROM:TO, to the address url and to
// no remote with a name, whose settings would add to what is said here; all of them or none, and only while the branch or tag of lease, REF:HASH,
// is that at the other side (no HASH: is not there); more of them stand with a blank between. A ref without FROM is taken away, under a lease of its own that says
// what it was, and trunk never. No hook runs. Straight is asked here too, as late as can be.
func Push(root, url, lease string, refs ...string) error {
	if url == "" || lease == "" || len(refs) == 0 {
		return errors.New("git push: where to, under which lease, and what?")
	}
	args := []string{"-c", "advice.graftFileDeprecated=false", // of the empty file of grafts below: git has seven lines on it
		"-c", "core.hooksPath=" + os.DevNull, "-c", "push.pushOption=", "-c", "push.gpgSign=false",
		"push", "--quiet", "--no-verify", "--no-follow-tags", "--recurse-submodules=no", "--atomic"}
	leases := strings.Fields(lease)
	for _, l := range leases {
		args = append(args, "--force-with-lease="+l)
	}
	args = append(args, url)
	for _, ref := range refs {
		id, to, _ := strings.Cut(ref, ":")
		if id == "" && away(to) && slices.ContainsFunc(leases, func(l string) bool { was, of := strings.CutPrefix(l, to+":"); return of && isID(was) }) {
			args = append(args, ref)
			continue
		}
		if !isID(id) || to == "" {
			return fmt.Errorf("git push: %q is not the whole id of an object, and the ref that it goes to", ref)
		}
		args = append(args, id+"^{object}:"+to) // a bare id would be the branch or the tag of that name, where there is one
	}
	if err := Straight(root, url); err != nil {
		return err
	}
	_, err := ask(append(Unled(os.Environ()), "GIT_GRAFT_FILE="+os.DevNull), root, args...)
	return err
}

// FixPush is what to do about Push's error: fix, but for a push that GitHub refuses because the account hides the address that its newest commit has.
func FixPush(err error, fix string) string {
	if err != nil && (strings.Contains(err.Error(), "GH007") || strings.Contains(err.Error(), "email privacy restrictions")) {
		return "the newest commit has an address that its account on GitHub hides. git log -1 --format='%an %ae, %cn %ce' shows them; git config user.email with the no-reply address of " +
			"https://github.com/settings/emails; make that commit anew where it was made: git commit --amend --reset-author --no-edit; and run it again. " +
			"GitHub looks at the newest commit alone: roads public addresses reads all of them"
	}
	return fix
}

// away is whether a ref may be taken away: a branch, by its whole name written in the one way, and trunk in no spelling, of which some are the same
// to a disk.
func away(ref string) bool {
	name, is := strings.CutPrefix(ref, "refs/heads/")
	return is && name != "" && path.Clean("/"+name) == "/"+name && !strings.EqualFold(name, Trunk)
}

var idRE = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// isID is whether s is an object's whole id, as git writes it.
func isID(s string) bool { return idRE.MatchString(s) }

// belowRE is what git leaves out of a ref's name, or puts to a name to find a ref.
var belowRE = regexp.MustCompile(`^refs/(?:heads/|tags/|remotes/)?|/HEAD$`)

// FixShadow is what to do about Shadowed's error.
const FixShadow = "nobody needs such a name. See what it is of, and take it away: git update-ref -d REF"

// Shadowed is an error where a ref here has the name of an object, or is another trunk than the branch: git takes some of them for what they
// are named after, and so does who reads the name.
func Shadowed(root string) error {
	out, err := Run(root, "for-each-ref", "--format=%(refname)")
	if err != nil {
		return err
	}
	for ref := range strings.Lines(out) {
		ref = strings.TrimSpace(ref)
		name := belowRE.ReplaceAllString(ref, "")
		if isID(strings.ToLower(name)) || name == Trunk && ref != "refs/heads/"+Trunk {
			return fmt.Errorf("the ref %s has the name of an object or of %s, and is neither", ref, Trunk)
		}
	}
	return nil
}
