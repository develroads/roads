package public

import (
	"bytes"
	"cmp"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// gitleaks, pinned: the version, and the hash of its source as Go's checksum log has it. The hash is compared here too, so that no setting
// of this machine brings another.
const (
	leaksModule  = "github.com/zricethezav/gitleaks/v8"
	leaksVersion = "v8.30.1"
	leaksSum     = "h1:PmEvCfVI7ti9dV3s5aMZUY7sS2GxRvG3yzih7E+cS3w="
)

// Secret is one find of gitleaks, without the secret.
type Secret struct {
	Rule string
	File string // below the directory
	Line int
}

// keep writes what is read to files for gitleaks, under names that no rule passes over.
type keep struct {
	dir string
	mu  sync.Mutex
	of  []Finding // by the files' numbers: whose they are
	err error
}

// namedRE are the files of which gitleaks has rules by their names.
var namedRE = regexp.MustCompile(`(?i)(\.php|\.tf|\.hcl|\.ya?ml|\.p12|\.pfx|nuget\.config)$`)

func newKeep(dir string) (*keep, error) {
	k := &keep{dir: filepath.Join(dir, "all")}
	// A secret that has to be found: gitleaks that finds nothing at all has not looked. It is put together here, so that it is none in this file.
	planted := "token = \"ghp" + "_" + "x7Kq2Lw9Zr4Tn8Vb3Mc6Pd1Hf5Jg0SyAeUiQo\"\n"
	return k, errors.Join(os.MkdirAll(k.dir, 0o700), os.WriteFile(filepath.Join(k.dir, "planted"), []byte(planted), 0o600))
}

func (k *keep) add(file, object, how string, line int, b []byte) {
	k.mu.Lock()
	n := len(k.of)
	k.of = append(k.of, Finding{File: file, How: how, Object: object})
	k.mu.Unlock()
	names := []string{itoa(n)}
	if m := namedRE.FindString(path.Base(file)); m != "" {
		names = append(names, itoa(n)+"-"+strings.ToLower(m))
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(k.dir, name), b, 0o600); err != nil {
			k.mu.Lock()
			k.err = err
			k.mu.Unlock()
		}
	}
}

// secrets are what gitleaks finds in all that was kept.
func (l *look) secrets(k *keep) (all []*Finding, err error) {
	if k.err != nil {
		return nil, errors.New("what is read cannot be written for gitleaks: " + errors.Unwrap(k.err).Error())
	}
	found, err := l.r.Secrets(k.dir)
	if err != nil {
		return nil, err
	}
	planted := false
	type place struct{ n, line int }
	seen := map[place]map[string][2]int{} // by the rule, how often: under the file's number, and under its other name
	for _, s := range found {
		if s.File == "planted" {
			planted = true
			continue
		}
		number, _, other := strings.Cut(s.File, "-")
		n, err := strconv.Atoi(number)
		if err != nil || n >= len(k.of) {
			return nil, errors.New("gitleaks tells of a file that it was not given")
		}
		at := place{n, s.Line}
		if seen[at] == nil {
			seen[at] = map[string][2]int{}
		}
		c := seen[at][s.Rule]
		if other {
			c[1]++
		} else {
			c[0]++
		}
		seen[at][s.Rule] = c
	}
	for at, rules := range seen {
		for rule, c := range rules {
			f := k.of[at.n]
			f.Kind, f.Line, f.Text, f.Why, f.Count = "secret", at.line, rule, kinds["secret"]+": "+rule, max(c[0], c[1])
			if f.How != "" {
				f.Line = 0
			}
			if !l.lists.accepts(&f) {
				all = append(all, &f)
			}
		}
	}
	slices.SortFunc(all, func(a, b *Finding) int {
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Object, b.Object), cmp.Compare(a.How, b.How), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Text, b.Text))
	})
	if !planted {
		return nil, errors.New("gitleaks did not find the secret that was planted for it: it has looked at nothing")
	}
	return all, nil
}

// Gitleaks runs the pinned gitleaks over the files in dir. Neither they nor this machine's settings say what it passes over.
func Gitleaks(dir string) ([]Secret, error) {
	own, err := os.MkdirTemp(filepath.Dir(dir), "gitleaks") // it is taken away with what dir is in
	if err != nil {
		return nil, err
	}
	conf, report := filepath.Join(own, "conf.toml"), filepath.Join(own, "report.json")
	if err := os.WriteFile(conf, []byte("[extend]\nuseDefault = true\n"), 0o600); err != nil {
		return nil, err
	}
	run := func(args ...string) ([]byte, error) {
		cmd := exec.Command("go", args...)
		cmd.Dir = own // no go.mod and no .gitleaksignore
		cmd.Env = append(os.Environ(), "GOFLAGS=", "GOWORK=off", "GOMAXPROCS="+itoa(workers))
		var out, errOut bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errOut
		if err := cmd.Run(); err != nil {
			return nil, fmt.Errorf("gitleaks (go %s): %w: %s", args[0], err, strings.TrimSpace(errOut.String()+out.String()))
		}
		return out.Bytes(), nil
	}
	at := leaksModule + "@" + leaksVersion
	out, err := run("mod", "download", "-json", at)
	if err != nil {
		return nil, err
	}
	var got struct{ Sum string }
	if err := json.Unmarshal(out, &got); err != nil || got.Sum != leaksSum {
		return nil, fmt.Errorf("gitleaks %s is not the one that is pinned: its hash is another", leaksVersion)
	}
	if _, err := run("run", at, "dir", "--config", conf, "--gitleaks-ignore-path", own, "--ignore-gitleaks-allow", "--redact=100", "--no-banner", "--no-color",
		"--log-level", "error", "--max-decode-depth", "5", "--exit-code", "0", "--report-format", "json", "--report-path", report, dir); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(report)
	if err != nil {
		return nil, err
	}
	return readReport(dir, b)
}

// readReport reads what gitleaks wrote.
func readReport(dir string, b []byte) (all []Secret, err error) {
	var found []struct {
		RuleID    string
		File      string
		StartLine int
	}
	if err := json.Unmarshal(b, &found); err != nil {
		return nil, errors.New("gitleaks' report is not understood")
	}
	for _, f := range found {
		rel, err := filepath.Rel(dir, f.File)
		if err != nil {
			return nil, err
		}
		all = append(all, Secret{f.RuleID, rel, f.StartLine})
	}
	return all, nil
}
