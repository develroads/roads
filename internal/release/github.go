package release

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/develroads/roads/internal/config"
	"github.com/develroads/roads/internal/git"
)

// gh asks github.com, through its own program and the login that has: of the variables that lead gh elsewhere none is passed on.
func (r Repo) gh(in string, args ...string) (string, error) {
	if err := r.Public.shut(); err != nil {
		return "", err
	}
	env := slices.DeleteFunc(os.Environ(), func(e string) bool {
		k, _, _ := strings.Cut(e, "=")
		return strings.HasPrefix(k, "GH_") && k != "GH_TOKEN" && k != "GH_CONFIG_DIR" || k == "GITHUB_ENTERPRISE_TOKEN"
	})
	return command(r.Root, append(env, "GH_HOST=github.com", "GH_PROMPT_DISABLED=1", "NO_COLOR=1"), in, "gh", args...)
}

// unanswered is why GitHub gave no answer, and what to do about it.
type unanswered struct {
	error
	fix    string
	passes bool // the line is at fault, or GitHub: the same question may have its answer in a while
	none   bool // GitHub, asked by one who is logged in, says that it has no such thing
}

var (
	// what gh says of a line, of GitHub's own trouble, and of too many questions
	passesRE = regexp.MustCompile(`(?i)HTTP (?:429|5\d\d)|status code: 5\d\d|rate limit|error connecting to|dial tcp|proxyconnect|no such host|connection re(?:fused|set)|` +
		`network is unreachable|timeout|timed out|deadline exceeded|\bEOF\b|no answer in`)
	// what git says of a line and of GitHub's own trouble; and of what passes, what a repeat within seconds does not mend
	lineRE = regexp.MustCompile(`(?i)could not resolve host|failed to connect|couldn't connect|empty reply from server|returned error: 5\d\d`)
	slowRE = regexp.MustCompile(`(?i)HTTP 429|rate limit|no answer in`)

	loginRE = regexp.MustCompile(`HTTP 401|401 Unauthorized|gh auth login`)
	noneRE  = regexp.MustCompile(`HTTP (?:404|422)|release not found`)
)

// repeats are the pauses before a question that the line has lost is asked again.
var repeats = []time.Duration{2 * time.Second, 5 * time.Second}

// reading asks what changes nothing, and in silence once or twice more where the line was at fault. A push, a tag and a page never go through here: whether
// such a thing has happened is not known when the line drops.
func reading(ask func() (string, error)) (string, error) {
	for i := 0; ; i++ {
		out, err := ask()
		if err == nil || i == len(repeats) || slowRE.MatchString(err.Error()) || !passesRE.MatchString(err.Error()) && !lineRE.MatchString(err.Error()) {
			return out, err
		}
		time.Sleep(repeats[i])
	}
}

// asks is gh, for a question.
func (r Repo) asks(args ...string) (string, error) {
	return reading(func() (string, error) { return r.gh("", args...) })
}

// remotely is git ls-remote.
func (r Repo) remotely(url string, refs ...string) (string, error) {
	return reading(func() (string, error) { return git.Run(r.Root, append([]string{"ls-remote", url}, refs...)...) })
}

const login = "gh auth login -h github.com, or a GH_TOKEN that is good; then run it again"

// hub asks GitHub for one thing, and says what kind of trouble there is where no answer comes. A gh that nobody is logged in with says "not found"
// of what is there: before that is believed, it is asked who asks.
func (r Repo) hub(args ...string) (string, *unanswered) {
	out, err := r.asks(args...)
	if err == nil {
		return out, nil
	}
	said := err.Error()
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return "", &unanswered{error: err, fix: "gh is GitHub's own program, https://cli.github.com: install it, and then: " + login}
	case passesRE.MatchString(said):
		return "", &unanswered{error: err, fix: "run it again once GitHub answers: it goes on where it was", passes: true}
	case loginRE.MatchString(said):
		return "", &unanswered{error: err, fix: login}
	case noneRE.MatchString(said):
		if no := r.nobody(); no != nil {
			return "", no
		}
		return "", &unanswered{error: err, fix: "gh auth status says who asks: may they see it? And is \"module\" in " + config.Name + " its name on GitHub?", none: true}
	}
	return "", &unanswered{error: err, fix: "gh auth status"}
}

// nobody is why it is not known that somebody is logged in: GitHub allows a stranger 60 questions an hour, and everybody else a thousand or more.
func (r Repo) nobody() *unanswered {
	out, err := r.asks("api", "rate_limit", "--jq", ".resources.core | {limit, remaining, used}")
	if err != nil {
		if passesRE.MatchString(err.Error()) {
			return &unanswered{error: err, fix: "run it again once GitHub answers: it goes on where it was", passes: true}
		}
		return &unanswered{error: err, fix: login}
	}
	var is struct {
		Limit int `json:"limit"`
	}
	if err := json.Unmarshal([]byte(out), &is); err != nil || is.Limit <= 60 {
		return &unanswered{error: errors.New("gh is not logged in at github.com, and GitHub says \"not found\" to a stranger, whatever is there"), fix: login}
	}
	return nil
}

// where GitHub is with a commit.
type stage int

const (
	settled stage = iota // it has said what it will say, or cannot be asked: waiting changes nothing
	open                 // something is not done, or the line is down
	unbegun              // the workflow that a landing asks for has not begun, and there is one
)

// checkFile is the workflow that has to have looked at a commit: roads init writes it, and it runs the gates and the tests. Any other says something else.
const checkFile = ".github/workflows/check.yml"

// result is how a workflow, a job or a check does. Each kind has more of its own.
type result struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Commit     string `json:"head_sha"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	URL        string `json:"html_url"`
}

// red is whether it is done, and neither good nor left out.
func (r result) red() bool {
	return r.Status == "completed" && r.Conclusion != "success" && r.Conclusion != "skipped" && r.Conclusion != "neutral"
}

// mend is what to do about a red one: nobody's code is wrong where it was only stopped.
func (r result) mend(fix string) string {
	if r.Conclusion == "cancelled" {
		return "it was stopped, and says nothing of the code. Run it again on GitHub, by that link or gh run rerun, and then this"
	}
	return fix
}

// tally counts what GitHub tells of by what each is, and not by how often it is told: a list that grows while its pages are asked for tells one twice, and
// another not at all.
type tally struct {
	ids   map[int64]bool
	total int
}

func (t *tally) add(id int64) {
	if t.ids == nil {
		t.ids = map[int64]bool{}
	}
	t.ids[id] = true
}

// whole tells where some of them were not seen.
func (t *tally) whole(ps *Problems, what, of string) {
	if len(t.ids) != t.total {
		ps.tell("run it again: the list may have grown while it was asked for", "GitHub has %d %s of %.12s, and told of %d", t.total, what, of, len(t.ids))
	}
}

// looked is GitHub's answer on that very commit, which it has as ref: its workflows, their jobs and other programs' checks, and the statuses that a third
// kind of program gives. Every workflow has to be done: a job that waits for another is no check yet, and those that are would all be green. checkFile has to
// have succeeded on it, whatever else is green. GitHub has checks of a commit before it lists the workflow: an empty list is never a yes. mend is what to do
// about a red one.
func (r Repo) looked(commit, ref, mend string) (at stage, ps Problems) {
	repo, err := home(r.Conf.Module)
	if ps.failed(err, "mend \"module\" in "+config.Name) {
		return settled, ps
	}
	type page struct {
		Total int `json:"total_count"`
		Runs  []struct {
			result
			Path  string `json:"path"`
			Event string `json:"event"`
		} `json:"workflow_runs"`
	}
	out, no := r.hub("api", "--paginate", "repos/"+repo+"/actions/runs?per_page=100&head_sha="+commit)
	if no != nil {
		return no.told(&ps), ps
	}
	var runs tally
	var good []int64 // the runs of checkFile that succeeded
	told := false    // of a workflow that blocks: whatever else is so, waiting changes nothing
	left := ""       // how a run of checkFile ended that neither succeeded nor is red
	err = pages(out, func(p page) {
		runs.total = max(runs.total, p.Total)
		for _, w := range p.Runs {
			runs.add(w.ID)
			file, _, _ := strings.Cut(w.Path, "@")
			ours := file == checkFile && (w.Event == "push" || w.Event == "workflow_dispatch") // a pull request's run looks at a merge that GitHub made, and at no commit of ours
			switch {
			case w.Commit != commit:
				ps.tell("gh run list", "GitHub answered of another commit, %.12s", w.Commit)
				told = true
			case w.Status != "completed":
				at = open
				ps.tell("wait for it: gh run watch", "on GitHub the workflow %q is not done: %s", w.Name, w.Status)
			case w.red():
				ps.tell(w.result.mend(mend), "on GitHub the workflow %q is not green: %s%s", w.Name, w.Conclusion, link(w.URL))
				told = true
			case ours && w.Conclusion == "success":
				good = append(good, w.ID)
			case ours:
				left = w.Conclusion
			}
		}
	})
	if ps.failed(err, "gh api") {
		return open, ps
	}
	runs.whole(&ps, "runs", commit)
	if at == open {
		return at, ps
	}
	again := "gh workflow run check.yml --ref " + ref + ", and this again once that is green"
	switch {
	case len(good) > 0:
		r.jobs(&ps, &at, repo, good, again)
	case told:
	case left != "":
		ps.tell(again, "on GitHub %s has not looked at %.12s: its run was %s", checkFile, commit, left)
	default:
		if all, err := git.Run(r.Root, "ls-tree", "--name-only", commit, checkFile); err == nil && all == "" {
			ps.tell("roads init writes it. Then run this again", "%.12s has no %s, and nothing else looks at what a landing asks: what was not looked at does not pass", commit, checkFile)
			return settled, ps
		}
		if ref != git.Trunk {
			again += ". Does it run on a push to land/**? If GitHub is only late, this alone, again, goes on with that commit"
		}
		ps.tell(again,
			"GitHub has not run %s on %.12s: what was not looked at does not pass", checkFile, commit)
		at = unbegun
	}
	if at != unbegun {
		at = max(at, r.green(&ps, repo, commit, mend), r.statuses(&ps, repo, commit, mend))
	}
	return at, ps
}

// jobs wants one of these runs of checkFile to have done every one of its jobs, and well: one that was left out has looked at nothing, and the run is green
// all the same.
func (r Repo) jobs(ps *Problems, at *stage, repo string, runs []int64, again string) {
	var first Problems
	for _, run := range runs {
		var bad Problems
		out, no := r.hub("api", "--paginate", fmt.Sprintf("repos/%s/actions/runs/%d/jobs?per_page=100", repo, run))
		if no != nil {
			*at = max(*at, no.told(ps))
			return
		}
		type page struct {
			Total int `json:"total_count"`
			Jobs  []struct {
				result
				Run int64 `json:"run_id"`
			} `json:"jobs"`
		}
		var all tally
		err := pages(out, func(p page) {
			all.total = max(all.total, p.Total)
			for _, j := range p.Jobs {
				all.add(j.ID)
				switch {
				case j.Run != run:
					bad.tell(again, "GitHub answered of another run, %d", j.Run)
				case j.Conclusion != "success":
					bad.tell(again+". A job that may be left out belongs in a workflow of its own", "on GitHub the job %q of %s has not looked at it: %s%s", j.Name, checkFile, or(j.Conclusion, j.Status), link(j.URL))
				}
			}
		})
		bad.failed(err, "gh api")
		all.whole(&bad, "jobs", fmt.Sprint(run))
		if len(all.ids) == 0 {
			bad.tell(again, "GitHub knows of no job of %s", checkFile)
		}
		if len(bad) == 0 {
			return
		}
		if len(first) == 0 {
			first = bad
		}
	}
	*ps = append(*ps, first...)
}

// told puts it to the problems, and says whether waiting may mend it.
func (no *unanswered) told(ps *Problems) stage {
	ps.tell(no.fix, "GitHub gave no answer: %s", no.error)
	if no.passes {
		return open
	}
	return settled
}

// link is an address behind a name, where there is one.
func link(url string) string {
	if url == "" {
		return ""
	}
	return ", " + url
}

// pages reads the answer of gh api --paginate, one document after another.
func pages[T any](out string, each func(T)) error {
	for dec := jsontext.NewDecoder(strings.NewReader(out)); ; {
		var page T
		if err := json.UnmarshalDecode(dec, &page); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
		each(page)
	}
}

// green wants the checks of that commit to be there, done and good: GitHub's own jobs, and what its apps look at.
func (r Repo) green(ps *Problems, repo, commit, mend string) (at stage) {
	out, no := r.hub("api", "--paginate", "repos/"+repo+"/commits/"+commit+"/check-runs?per_page=100")
	if no != nil {
		return no.told(ps)
	}
	good := 0
	var all tally
	type page struct {
		Total int      `json:"total_count"`
		Runs  []result `json:"check_runs"`
	}
	err := pages(out, func(p page) {
		all.total = max(all.total, p.Total)
		for _, run := range p.Runs {
			all.add(run.ID)
			switch {
			case run.Commit != commit:
				ps.tell("gh run list", "GitHub answered of another commit, %.12s", run.Commit)
			case run.Status != "completed":
				at = open
				ps.tell("wait for it: gh run watch", "on GitHub %q is not done: %s%s", run.Name, run.Status, link(run.URL))
			case run.Conclusion == "success":
				good++
			case run.red():
				ps.tell(run.mend(mend), "on GitHub %q is not green: %s%s", run.Name, run.Conclusion, link(run.URL))
			}
		}
	})
	if ps.failed(err, "gh api") {
		return at
	}
	all.whole(ps, "checks", commit)
	if good == 0 {
		ps.tell("let the workflows run: gh workflow run check.yml", "GitHub has no good check of %.12s: what was not looked at does not pass", commit)
	}
	return at
}

// statuses wants none of the commit's statuses to be red or open. They are the older way to say how a commit does, and other programs still use it:
// none of them is in the list of checks. That there are none is well, and GitHub calls it "pending".
func (r Repo) statuses(ps *Problems, repo, commit, mend string) (at stage) {
	out, no := r.hub("api", "--paginate", "repos/"+repo+"/commits/"+commit+"/status?per_page=100")
	if no != nil {
		return no.told(ps)
	}
	answers := 0
	var all tally
	type page struct {
		Total    int    `json:"total_count"`
		Commit   string `json:"sha"`
		Statuses []struct {
			ID    int64  `json:"id"`
			Name  string `json:"context"`
			State string `json:"state"`
			URL   string `json:"target_url"`
		} `json:"statuses"`
	}
	err := pages(out, func(p page) {
		answers++
		all.total = max(all.total, p.Total)
		if p.Commit != commit {
			ps.tell("gh run list", "GitHub answered of another commit, %.12s", p.Commit)
		}
		for _, s := range p.Statuses {
			all.add(s.ID)
			switch s.State {
			case "success":
			case "pending":
				at = open
				ps.tell("wait for it", "on GitHub the status %q is not done: %s%s", s.Name, s.State, link(s.URL))
			default:
				ps.tell(mend, "on GitHub the status %q is not green: %s%s", s.Name, s.State, link(s.URL))
			}
		}
	})
	if ps.failed(err, "gh api") {
		return at
	}
	if answers == 0 {
		ps.tell("run it again", "GitHub said nothing of the statuses of %.12s", commit)
	}
	all.whole(ps, "statuses", commit)
	return at
}

// asking is how many commits of a branch are asked for their pull request.
const asking = 10

// pulls notes the pull requests that are still open for what has landed: GitHub closes one only when its own commits are on trunk, and one commit for all
// of them is none of them.
func (r Repo) pulls(d *Landed, p parcel) {
	repo, err := home(r.Conf.Module)
	all, err2 := git.Run(r.Root, "rev-list", fmt.Sprint("--max-count=", asking), p.base+".."+p.tip)
	if err != nil || err2 != nil {
		return
	}
	for commit := range strings.Lines(all) {
		out, no := r.hub("api", "repos/"+repo+"/commits/"+strings.TrimSpace(commit)+"/pulls?per_page=100")
		if no != nil && no.none { // it was mended here, and GitHub has never had it
			continue
		}
		var is []struct {
			Number int    `json:"number"`
			State  string `json:"state"`
			URL    string `json:"html_url"`
		}
		if no != nil {
			err = no
		} else {
			err = json.Unmarshal([]byte(out), &is)
		}
		if err != nil {
			d.note("whether a pull request of it is still open is not known: %v", err)
			return
		}
		for _, one := range is {
			if one.State == "open" {
				d.note("the pull request %s is still open: gh pr close %d --repo %s --comment 'Landed as %.12s'", one.URL, one.Number, repo, p.commit)
			}
		}
		if len(is) > 0 {
			return
		}
	}
}
