package release

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/develroads/roads/internal/release/lab"
)

// recorded is an answer of the real GitHub, or what gh said in place of one: asked of a repository that was made for that, with other names in it, and
// without the fields nobody reads.
func recorded(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "github", name))
	must(t, err)
	return string(b)
}

// hides is an origin that refuses as GitHub does where an account hides its address.
const hides = "#!/bin/sh\necho 'error: GH007: Your push would publish a private email address.' >&2\nexit 1\n"

const workflow = ".github/workflows/check.yml"

// TestGitHubSays: what the real GitHub has answered, taken as it is: red blocks whoever says it, open is waited for, and nothing is never a yes.
func TestGitHubSays(t *testing.T) {
	all := map[string]string{}
	for _, f := range []string{"checks-fresh-1", "checks-red", "checks-red-land", "checks-running", "runs-fresh-1", "runs-fresh-2", "runs-red", "runs-running", "statuses-none", "statuses-red"} {
		all[f] = recorded(t, f+".json")
	}
	good, one := lab.Workflows("completed", "success"), lab.Runs("completed", "success")
	pending := strings.Replace(all["statuses-red"], `"context": "another-ci"`, `"context": "slow-ci"`, 1)
	pending = strings.Replace(pending, `"state": "failure", "desc`, `"state": "pending", "desc`, 1)
	l := lab.New(t)
	bare := l.Git("rev-parse", "HEAD")
	l.Put(workflow, "on: push\n")
	l.Commit("ci: a workflow")
	for name, v := range map[string]struct {
		workflows, checks, statuses string
		at                          stage
		words                       []string
	}{
		"nothing yet, and a check that waits": {all["runs-fresh-1"], all["checks-fresh-1"], all["statuses-none"], unbegun, []string{"GitHub has not run " + workflow + " on "}},
		"queued":                              {all["runs-fresh-2"], all["checks-fresh-1"], all["statuses-none"], open, []string{`"check" is not done: queued`}},
		"running":                             {all["runs-running"], all["checks-running"], all["statuses-none"], open, []string{`"check" is not done: queued`}},
		"red":                                 {all["runs-red"], all["checks-red"], all["statuses-none"], settled, []string{`the workflow "check" is not green: failure, https://github.com/example/lib/actions/runs/1000003 `, `"gates" is not green: failure, https://github.com/example/lib/actions/runs/1000003/job/1000006 `}},
		"a red status":                        {good, one, all["statuses-red"], settled, []string{`the status "another-ci" is not green: failure =`}},
		"a status that waits":                 {good, one, pending, open, []string{`the status "slow-ci" is not done: pending`}},
		"a status with a fault":               {good, one, strings.ReplaceAll(all["statuses-red"], `"failure"`, `"error"`), settled, []string{`"another-ci" is not green: error`}},
		"a check that waits":                  {good, all["checks-running"], all["statuses-none"], open, []string{`"systems (macos-latest)" is not done: in_progress`, "windows", `"gates" is not done`, "has no good check"}},
		"no status is well":                   {good, one, all["statuses-none"], settled, nil},
		"more checks":                         {good, strings.Replace(one, `:1,`, `:2,`, 1), all["statuses-none"], settled, []string{"GitHub has 2 checks of "}},
		"more statuses":                       {good, one, strings.Replace(all["statuses-none"], `"total_count": 0`, `"total_count": 1`, 1), settled, []string{"GitHub has 1 statuses of "}},
		"red on the second page":              {good, one, strings.Replace(all["statuses-none"], `"total_count": 0`, `"total_count": 1`, 1) + all["statuses-red"], settled, []string{`"another-ci" is not green`}},
		"a workflow of another":               {strings.Replace(good, "THE COMMIT", strings.Repeat("c", 40), 1), one, all["statuses-none"], settled, []string{"GitHub answered of another commit, cccccccccccc"}},
		"more workflows":                      {strings.Replace(good, `:1,`, `:2,`, 1), one, all["statuses-none"], settled, []string{"GitHub has 2 runs of "}},
		"checks of another":                   {good, strings.Replace(one, "THE COMMIT", strings.Repeat("a", 40), 1), all["statuses-none"], settled, []string{"GitHub answered of another commit, aaaaaaaaaaaa", "has no good check"}},
		"statuses of another":                 {good, one, strings.Replace(all["statuses-none"], "THE COMMIT", strings.Repeat("b", 40), 1), settled, []string{"GitHub answered of another commit, bbbbbbbbbbbb"}},
		"no word of the statuses":             {good, one, "", settled, []string{"GitHub said nothing of the statuses of "}},
		"a first page that knows of more":     {good, strings.Replace(one, `:1,`, `:3,`, 1) + strings.NewReplacer(`:1,`, `:2,`, "2000", "2001").Replace(one), all["statuses-none"], settled, []string{"GitHub has 3 checks of "}},
		"a second page that knows of more":    {good, strings.Replace(one, `:1,`, `:2,`, 1) + strings.NewReplacer(`:1,`, `:3,`, "2000", "2001").Replace(one), all["statuses-none"], settled, []string{"GitHub has 3 checks of "}},
		"a first page with more statuses":     {good, one, strings.ReplaceAll(strings.Replace(all["statuses-red"], `"total_count": 1`, `"total_count": 2`, 1)+all["statuses-red"], "failure", "success"), settled, []string{"GitHub has 2 statuses of "}},
		"a first page with more workflows":    {strings.Replace(good, `:1,`, `:2,`, 1) + good, one, all["statuses-none"], settled, []string{"GitHub has 2 runs of "}},
		"one check twice, and one unseen":     {good, strings.ReplaceAll(one+one, `:1,`, `:2,`), all["statuses-none"], settled, []string{"GitHub has 2 checks of "}},
		"one status twice, and one unseen":    {good, one, strings.ReplaceAll(strings.Repeat(strings.ReplaceAll(all["statuses-red"], "failure", "success"), 2), `"total_count": 1`, `"total_count": 2`), settled, []string{"GitHub has 2 statuses of "}},
		"one workflow twice, and one unseen":  {strings.ReplaceAll(good+good, `:1,`, `:2,`), one, all["statuses-none"], settled, []string{"GitHub has 2 runs of "}},
		"a check that was stopped":            {good, lab.Runs("completed", "success", "completed", "cancelled"), all["statuses-none"], settled, []string{`"check 1" is not green: cancelled => it was stopped, and says nothing of the code. Run it again`}},
		"no JSON":                             {good, one, "{", settled, []string{"unexpected EOF"}},
	} {
		l.GitHubSays("workflows", v.workflows)
		l.GitHubSays("runs", v.checks)
		l.GitHubSays("statuses", v.statuses)
		at, ps := at(l).looked(l.Git("rev-parse", "HEAD"), "trunk", "mend it")
		if wants(t, name, ps, v.words...); at != v.at {
			t.Errorf("%s: %d", name, at)
		}
	}
	l.GitHubSays("workflows", all["runs-fresh-1"])
	l.GitHubSays("statuses", all["statuses-none"])
	at, ps := at(l).looked(bare, "trunk", "mend it")
	if wants(t, "no workflow", ps, " has no "+workflow+", and nothing else looks at what a landing asks"); at != settled {
		t.Error("what never comes is waited for")
	}
}

// TestGitHubLooked: only a run of check.yml that succeeded on that very commit, each of its jobs with it, is a yes, whatever else is green; and what else is
// red still blocks.
func TestGitHubLooked(t *testing.T) {
	const none, again = "GitHub has not run " + workflow + " on ", "gh workflow run check.yml --ref trunk"
	good := lab.Workflows("completed", "success")
	other := strings.ReplaceAll(good, "check.yml", "codeql.yml")
	ran := lab.Jobs("completed", "success", "completed", "success")
	two := lab.Workflows("completed", "success", "completed", "success")
	twice := strings.ReplaceAll(two, "other.yml", "check.yml")
	first := lab.Jobs("completed", "skipped", "completed", "success")
	l := lab.New(t)
	l.Put(workflow, "on: push\n")
	l.Commit("ci: a workflow")
	for name, v := range map[string]struct {
		workflows, jobs string
		at              stage
		words           []string
	}{
		"it, and it is good":         {good, ran, settled, nil},
		"by hand":                    {strings.Replace(good, `"push"`, `"workflow_dispatch"`, 1), ran, settled, nil},
		"with its branch":            {strings.Replace(good, "check.yml", "check.yml@refs/heads/trunk", 1), ran, settled, nil},
		"another alone":              {other, ran, unbegun, []string{none}},
		"one with a name like it":    {strings.Replace(good, "check.yml", "check.yml.yml", 1), ran, unbegun, []string{none}},
		"of a pull request":          {strings.Replace(good, `"push"`, `"pull_request"`, 1), ran, unbegun, []string{none}},
		"skipped":                    {lab.Workflows("completed", "skipped", "completed", "success"), ran, settled, []string{workflow + " has not looked at "}},
		"neutral":                    {lab.Workflows("completed", "neutral"), ran, settled, []string{"its run was neutral => " + again}},
		"stopped":                    {lab.Workflows("completed", "cancelled"), ran, settled, []string{`"workflow 0" is not green: cancelled => it was stopped, and says nothing of the code. Run it again on GitHub`}},
		"red beside it":              {lab.Workflows("completed", "success", "completed", "failure"), ran, settled, []string{`"workflow 1" is not green: failure => mend it`}},
		"another, red":               {strings.ReplaceAll(lab.Workflows("completed", "failure"), "check.yml", "codeql.yml"), ran, settled, []string{`"workflow 0" is not green: failure => mend it`}},
		"another left out beside it": {lab.Workflows("completed", "success", "completed", "skipped"), ran, settled, nil},
		"a job left out":             {good, first, settled, []string{`the job "job 0" of ` + workflow + " has not looked at it: skipped => " + again}},
		"a job not done":             {good, lab.Jobs("completed", "success", "in_progress", ""), settled, []string{`"job 1" of ` + workflow + " has not looked at it: in_progress"}},
		"no job":                     {good, lab.Jobs(), settled, []string{"GitHub knows of no job of " + workflow}},
		"jobs of another run":        {good, strings.ReplaceAll(ran, "THE RUN", "7"), settled, []string{"GitHub answered of another run, 7", "GitHub answered of another run, 7"}},
		"more jobs":                  {good, strings.Replace(ran, ":2,", ":3,", 1) + ran, settled, []string{"GitHub has 3 jobs of 1000, and told of 2"}},
		"no JSON":                    {good, "{", settled, []string{"unexpected EOF", "GitHub knows of no job"}},
		"twice, and none is whole":   {twice, first, settled, []string{`"job 0"`}},
	} {
		l.GitHubSays("workflows", v.workflows)
		l.GitHubSays("jobs", v.jobs)
		at, ps := at(l).looked(l.Git("rev-parse", "HEAD"), "trunk", "mend it")
		if wants(t, name, ps, v.words...); at != v.at {
			t.Errorf("%s: %d", name, at)
		}
	}
	// two runs of it on one commit: one of them has to be whole
	l.GitHubSays("workflows", twice)
	l.GitHubSays("jobs", first)
	l.GitHubSays("jobs.next", ran)
	at1, ps := at(l).looked(l.Git("rev-parse", "HEAD"), "trunk", "mend it")
	if wants(t, "the second is whole", ps); at1 != settled {
		t.Error(at1)
	}
	l.GitHubSays("jobs", first)
	l.GitHubSays("jobs.next", lab.Jobs())
	_, ps = at(l).looked(l.Git("rev-parse", "HEAD"), "trunk", "mend it")
	wants(t, "neither is whole", ps, `"job 0"`)
	l.GitHubSays("workflows", other)
	if _, ps = at(l).looked(l.Git("rev-parse", "HEAD"), "trunk", "mend it"); strings.Contains(words(ps), "land/**") || !strings.Contains(words(ps), again) {
		t.Error(words(ps))
	}
	if _, ps = at(l).looked(l.Git("rev-parse", "HEAD"), "land/x", "mend it"); !strings.Contains(words(ps), "--ref land/x, and this again once that is green. Does it run on a push to land/**?") {
		t.Error(words(ps))
	}
	for _, s := range []string{"actions/runs?", "actions/runs/1001/jobs?per_page=100", "commits/" + l.Git("rev-parse", "HEAD") + "/status?", "commits/" + l.Git("rev-parse", "HEAD") + "/check-runs?"} {
		if !strings.Contains(l.Asked("asked"), "api --paginate repos/example/lib/"+s) {
			t.Errorf("not all pages of %s", s)
		}
	}
}

// TestLandBegins: a workflow that has not begun is waited for, in words that refuse nothing yet, and each time anew.
func TestLandBegins(t *testing.T) {
	l := lab.New(t)
	quick(t)
	was := start
	start = 1
	t.Cleanup(func() { start = was })
	l.Put(workflow, "on: push\n")
	gated(l, "true")
	branched(l, bye, "Bye", said)
	for i, s := range []string{lab.Workflows(), lab.Workflows("queued", ""), lab.Workflows(), lab.Workflows("completed", "success")} {
		l.GitHubSays("workflows"+strings.Repeat(".next", i), s)
	}
	l.Setenv(Merge, "1")
	r := at(l)
	var out bytes.Buffer
	r.Say = &out
	d, ps := r.Land(Landing{bye, "", time.Minute})
	if wants(t, "begins", ps); !d.Landed {
		t.Errorf("%+v", d)
	}
	if s := out.String(); strings.Count(s, "== GitHub: "+workflow+" has not begun yet. It is waited for, 1ns at most\n") != 2 || strings.Contains(s, "does not pass") {
		t.Error(s)
	}
}

// TestGitHubSilent: no answer is told apart: a line that is down passes; nobody logged in, a wrong name and no gh do not.
func TestGitHubSilent(t *testing.T) {
	stranger := strings.Replace(recorded(t, "rate-limit.json"), "5000", "60", 1)
	const missing, login = "gh: Not Found (HTTP 404)\n", "gh auth login -h github.com"
	for name, v := range map[string]struct {
		said, rate, rateFails string
		at                    stage
		words                 string
	}{
		"offline":              {recorded(t, "offline.txt"), "", "", open, "connection refused => run it again once GitHub answers"},
		"offline by its name":  {"error connecting to api.github.com\ncheck your internet connection or https://githubstatus.com\n", "", "", open, "error connecting"},
		"GitHub's own trouble": {"gh: Bad Gateway (HTTP 502)\n", "", "", open, "HTTP 502"},
		"too many questions":   {"gh: API rate limit exceeded for user (HTTP 403)\n", "", "", open, "rate limit"},
		"no login":             {recorded(t, "no-login.txt"), "", "", settled, "=> " + login},
		"a login that is over": {recorded(t, "bad-login.txt"), "", "", settled, "=> " + login},
		"a stranger's 404":     {missing, stranger, "", settled, `gh is not logged in at github.com, and GitHub says "not found" to a stranger, whatever is there => ` + login},
		"no word of who asks":  {missing, "x", "", settled, "gh is not logged in"},
		"offline by then":      {missing, "", recorded(t, "offline.txt"), open, "connection refused"},
		"over by then":         {missing, "", recorded(t, "bad-login.txt"), settled, "=> " + login},
		"a 404":                {missing, recorded(t, "rate-limit.json"), "", settled, `HTTP 404) => gh auth status says who asks: may they see it? And is "module" in roads.json`},
		"unknown":              {recorded(t, "unknown.txt"), "", "", settled, "No commit found for SHA"},
		"something else":       {"no such thing\n", "", "", settled, "no such thing => gh auth status"},
	} {
		t.Run(name, func(t *testing.T) {
			l := lab.New(t)
			for _, what := range []string{"workflows", "jobs", "runs", "statuses"} {
				l.GitHubSays(what+".fails", v.said)
				if v.rate != "" {
					l.GitHubSays("rate", v.rate)
				}
				if v.rateFails != "" {
					l.GitHubSays("rate.fails", v.rateFails)
				}
				at, ps := at(l).looked(l.Git("rev-parse", "HEAD"), "trunk", "mend it")
				if wants(t, what, ps, v.words); at != v.at {
					t.Errorf("%s: %d", what, at)
				}
				must(t, os.Remove(filepath.Join(l.GitHub, what+".fails")))
			}
		})
	}
	l := lab.New(t)
	must(t, os.Remove(filepath.Join(filepath.Dir(l.GitHub), "bin", "gh")))
	bin := t.TempDir()
	for _, name := range []string{"git", "go"} {
		real, err := exec.LookPath(name)
		must(t, err)
		must(t, os.Symlink(real, filepath.Join(bin, name)))
	}
	t.Setenv("PATH", bin)
	at, ps := at(l).looked(l.Git("rev-parse", "HEAD"), "trunk", "mend it")
	if wants(t, "no gh", ps, "https://cli.github.com: install it"); at != settled {
		t.Error("a program that is not there is waited for")
	}
}

// TestLandSilent: a landing says at once what is wrong with GitHub, and waits only for what waiting may mend.
func TestLandSilent(t *testing.T) {
	for name, v := range map[string]struct {
		file, says, word string
		waits            bool
	}{
		"no login":    {"workflows.fails", recorded(t, "no-login.txt"), "gh auth login -h github.com", false},
		"offline":     {"workflows.fails", recorded(t, "offline.txt"), "connection refused", true},
		"none begins": {"workflows", recorded(t, "runs-fresh-1.json"), "GitHub has not run " + workflow + " on", false},
		"a slow one":  {"statuses", strings.ReplaceAll(recorded(t, "statuses-red.json"), `"failure"`, `"pending"`), `"another-ci" is not done: pending`, true},
	} {
		t.Run(name, func(t *testing.T) {
			l := lab.New(t)
			quick(t)
			was := start
			start = 300 * time.Millisecond
			t.Cleanup(func() { start = was })
			l.Put(workflow, "on: push\n")
			gated(l, "true")
			branched(l, bye, "Bye", said)
			l.GitHubSays(v.file, v.says)
			l.Setenv(Merge, "1")
			r := at(l)
			var out bytes.Buffer
			r.Say = &out
			d, ps := r.Land(Landing{bye, "", 3 * time.Second})
			refused(t, name, ps, v.word)
			if waited := strings.Contains(words(ps), "not waited for any longer"); waited != v.waits || d.Landed {
				t.Errorf("waited: %t, landed: %t\n%s", waited, d.Landed, words(ps))
			}
			if _, s, _ := strings.Cut(out.String(), "== GitHub: waiting"); v.waits && strings.Count(s, v.word) != 1 || v.waits && strings.Contains(s[:strings.Index(s, v.word)], "so far") {
				t.Errorf("not said once, and at once:\n%s", s)
			}
		})
	}
}

// TestPull: a pull request that has landed as another commit is told of, with the command that closes it, whichever of the branch's commits GitHub has.
func TestPull(t *testing.T) {
	const open = "the pull request https://github.com/example/lib/pull/1 is still open: gh pr close 1 --repo example/lib --comment 'Landed as "
	for name, v := range map[string]struct{ file, says, word string }{
		"open":        {"pulls", recorded(t, "pulls-open.json"), open},
		"closed":      {"pulls", strings.Replace(recorded(t, "pulls-open.json"), `"open"`, `"closed"`, 1), ""},
		"none":        {"pulls", "[]", ""},
		"never there": {"pulls.fails", recorded(t, "unknown.txt"), ""},
		"offline":     {"pulls.fails", recorded(t, "offline.txt"), "whether a pull request of it is still open is not known: "},
	} {
		t.Run(name, func(t *testing.T) {
			l := lab.New(t)
			quick(t)
			gated(l, "true")
			branched(l, bye, "Bye", said)
			l.Put("x.md", "x\n") // trunk goes on, and what lands is another commit
			l.Commit("chore: x")
			l.Git("push", "-q", "origin", "trunk")
			l.GitHubSays(v.file, v.says)
			d, ps := land(l, bye, "")
			wants(t, name, ps)
			i := slices.IndexFunc(d.Notes, func(s string) bool { return strings.Contains(s, "pull request") })
			if v.word == "" && i >= 0 || v.word != "" && (i < 0 || !strings.HasPrefix(d.Notes[i], v.word)) || v.word == open && !strings.HasSuffix(d.Notes[i], d.Commit[:12]+"'") || !d.Landed {
				t.Errorf("%+v", d)
			}
		})
	}
}

// TestPageNobody: "release not found" is believed only of one who is logged in: a second page is not made, and none is not said.
func TestPageNobody(t *testing.T) {
	stranger := strings.Replace(recorded(t, "rate-limit.json"), "5000", "60", 1)
	l := lab.New(t)
	passed(l, "v0.1.0")
	l.GitHubSays("broken", "HTTP 500")
	_, ps := tag(l, "v0.1.0")
	wants(t, "no page", ps, "HTTP 500")
	must(t, os.Remove(filepath.Join(l.GitHub, "broken")))
	t.Setenv(Approved, "v0.1.0")
	l.GitHubSays("rate", stranger)
	_, ps = at(l).Page(version(t, "v0.1.0"))
	wants(t, "a stranger", ps, "gh is not logged in at github.com")
	if s := l.Asked("asked"); strings.Count(s, "release create") != 1 {
		t.Error(s)
	}
}

// TestLandHides: a landing that GitHub refuses for an address says what to do about that, and goes on once it is done.
func TestLandHides(t *testing.T) {
	l := lab.New(t)
	quick(t)
	gated(l, "true")
	branched(l, bye, "Bye", said)
	hook := filepath.Join(l.Origin, "hooks", "pre-receive")
	l.Put(hook, hides)
	must(t, os.Chmod(hook, 0o755))
	_, ps := land(l, bye, "")
	wants(t, "hidden", ps, "=> the newest commit has an address that its account on GitHub hides")
	must(t, os.Remove(hook))
	d, ps := land(l, bye, "")
	if wants(t, "again", ps); !d.Landed {
		t.Errorf("%+v", d)
	}
}

// TestRepeats: a question that the line has lost is asked twice more, in silence; what an answer says is believed at once, and what changes something is
// never sent again.
func TestRepeats(t *testing.T) {
	const down = "dial tcp 192.0.2.1:443: i/o timeout\n"
	for name, v := range map[string]struct {
		says  []string // instead of an answer, one after another
		asked int
		words []string
	}{
		"once":            {[]string{down, ""}, 2, nil},
		"twice":           {[]string{down, "gh: Bad Gateway (HTTP 502)\n", ""}, 3, nil},
		"three times":     {[]string{down, down, down, ""}, 3, []string{"i/o timeout => run it again once GitHub answers"}},
		"another trouble": {[]string{down, "no such thing\n", ""}, 2, []string{"no such thing"}},
		"an answer":       {[]string{"no such thing\n", ""}, 1, []string{"no such thing"}},
		"too many":        {[]string{"gh: API rate limit exceeded for user (HTTP 403)\n", ""}, 1, []string{"rate limit"}},
		"too many, 429":   {[]string{"gh: slow down (HTTP 429)\n", ""}, 1, []string{"HTTP 429"}},
	} {
		l := lab.New(t)
		file := "statuses.fails"
		for _, s := range v.says {
			l.GitHubSays(file, s)
			file += ".next"
		}
		r := at(l)
		var ps Problems
		r.statuses(&ps, "example/lib", l.Git("rev-parse", "HEAD"), "mend it")
		wants(t, name, ps, v.words...)
		if n := strings.Count(l.Asked("asked"), "/status?"); n != v.asked {
			t.Errorf("%s: asked %d times", name, n)
		}
	}

	l := lab.New(t)
	l.GitHubSays("visibility.fails", down)
	l.GitHubSays("visibility.fails.next", "")
	passed(l, "v0.1.0")
	l.GitHubSays("broken", down)
	_, ps := tag(l, "v0.1.0")
	if wants(t, "a page", ps, "i/o timeout"); strings.Count(l.Asked("asked"), "release create") != 1 {
		t.Errorf("a page is made once:\n%s", l.Asked("asked"))
	}
	must(t, os.Remove(filepath.Join(l.GitHub, "broken")))
	ps = nil
	at(l).public(&ps, "v0.1.0")
	wants(t, "who sees it", ps)
}

// TestRepeatsGit: the same for what git reads of origin, and a push that the line has lost is not sent again.
func TestRepeatsGit(t *testing.T) {
	l := lab.New(t)
	passed(l, "v0.1.0")
	real, err := exec.LookPath("git")
	must(t, err)
	bin := t.TempDir()
	stub := func(says string) {
		t.Helper()
		l.Put(filepath.Join(bin, "git"), `#!/bin/sh
for a; do case $a in
ls-remote) echo x >>'`+bin+`/reads'; if test -e '`+bin+`/down'; then rm '`+bin+`/down'; echo "`+says+`" >&2; exit 128; fi ;;
push) echo x >>'`+bin+`/pushes'; echo "fatal: unable to access 'https://github.com/': Failed to connect to github.com port 443" >&2; exit 128 ;;
esac; done
exec '`+real+`' "$@"
`)
		must(t, os.Chmod(filepath.Join(bin, "git"), 0o755))
		l.Put(filepath.Join(bin, "down"), "")
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for says, good := range map[string]bool{
		"fatal: unable to access 'https://github.com/': Failed to connect to github.com port 443": true,
		"fatal: unable to access 'https://github.com/': Could not resolve host: github.com":       true,
		"ssh: connect to host github.com port 22: Operation timed out":                            true,
		"fatal: unable to access 'https://github.com/': The requested URL returned error: 502":    true,
		"fatal: unable to access 'https://github.com/': Empty reply from server":                  true,
		"fatal: unable to access 'https://github.com/': The requested URL returned error: 403":    false,
		"fatal: repository not found": false,
	} {
		stub(says)
		if o, err := at(l).remote(l.Origin); (err == nil && o.trunk != "") != good {
			t.Errorf("%s: %+v, %v", says, o, err)
		}
	}
	stub("Connection reset by peer")
	_, ps := tag(l, "v0.1.0")
	wants(t, "tag", ps, "v0.1.0 is signed here, and not pushed")
	if n, _ := os.ReadFile(filepath.Join(bin, "pushes")); string(n) != "x\n" {
		t.Errorf("pushed: %q", n)
	}
}
