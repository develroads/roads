package alone

import (
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestMain(m *testing.M) { Main(m) }

// TestShut: git, Go and who asks by HTTP are stopped before they look for the address. That one is nobody's by RFC 2606, whatever fails here.
func TestShut(t *testing.T) {
	stopped := func(when string) {
		t.Helper()
		t.Chdir(t.TempDir())
		for _, url := range []string{"https://alone.invalid/x", "http://alone.invalid/x", "git://alone.invalid/x", "ssh://alone.invalid/x", "git@alone.invalid:x"} {
			out, err := exec.Command("git", "ls-remote", url).CombinedOutput()
			if err == nil || !strings.Contains(string(out), "not allowed") {
				t.Errorf("%s: git asks %s: %v\n%s", when, url, err, out)
			}
		}
		for _, private := range []string{"", "alone.invalid"} {
			cmd := exec.Command("go", "list", "-m", "alone.invalid/x@v1.0.0")
			cmd.Env = append(os.Environ(), "GOPRIVATE="+private, "GOFLAGS=-mod=mod")
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), "disabled by GOPROXY=off") {
				t.Errorf("%s: Go asks, GOPRIVATE=%s: %v\n%s", when, private, err, out)
			}
		}
		if os.Getenv("GIT_SSH_COMMAND") != "false" {
			t.Errorf("%s: git, where it may use ssh, has a real one", when)
		}
	}
	stopped("from the start")
	for _, url := range []string{"http://alone.invalid", "https://alone.invalid"} {
		if r, err := http.Get(url); err == nil || !strings.Contains(err.Error(), "127.0.0.1:9") {
			t.Errorf("%s is asked: %v %v", url, r, err)
		}
	}
	t.Setenv("GIT_ALLOW_PROTOCOL", "https:ssh:git:http")
	t.Setenv("GIT_DIR", "/nowhere")
	t.Setenv("GIT_SSH_COMMAND", "ssh")
	t.Setenv("GOPROXY", "direct")
	t.Setenv("GONOPROXY", "alone.invalid") // set to none already where a gate runs this
	t.Setenv("ROADS_X", "x")
	t.Setenv("SSH_AUTH_SOCK", "x")
	Free(t)
	stopped("freed")
	for _, k := range []string{"GIT_DIR", "ROADS_X", "SSH_AUTH_SOCK"} {
		if _, set := os.LookupEnv(k); set {
			t.Errorf("%s is still set", k)
		}
	}
}

// TestLocal: git may ask this machine by HTTP then, and still nobody else.
func TestLocal(t *testing.T) {
	Free(t)
	Local(t)
	out, err := exec.Command("git", "ls-remote", "http://alone.invalid/x").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "127.0.0.1") {
		t.Errorf("%s, %v", out, err)
	}
}

// TestAlone: every directory of tests begins by shutting the ways out, and no test opens them again or takes git's variables away by itself.
func TestAlone(t *testing.T) {
	// the tools are another module, which has this in its own words
	begins := regexp.MustCompile(`(?m)^func TestMain\(m \*testing\.M\) \{ (alone|lab)\.Main\(m\) \}$|^func TestMain\(m \*testing\.M\) \{\n\tos\.Setenv\("GIT_ALLOW_PROTOCOL", "file"\)\n\tos\.Setenv\("GOPROXY", "off"\)$`)
	set := `(?:etenv\("|")(?:GIT_ALLOW_PROTOCOL|GIT_SSH|GIT_SSH_COMMAND|(?i:https?|all|no)_proxy)(?:"[,:]|=)`
	opens := regexp.MustCompile(set + `|"GOPROXY[^\n]*(?:direct|https://)|HasPrefix\(\w+, "GIT_"\)|\bClearenv\(`)
	dirs := map[string]bool{}
	err := filepath.WalkDir(filepath.Join("..", ".."), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == ".bin") {
			return filepath.SkipDir
		}
		if !strings.HasSuffix(p, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(p)
		dir := filepath.Dir(p)
		if filepath.Base(dir) == "alone" {
			return err
		}
		dirs[dir] = dirs[dir] || begins.Match(b)
		if !strings.Contains(p, "tools") && opens.Match(b) {
			t.Errorf("%s: %s is for alone", p, opens.Find(b))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for dir, is := range dirs {
		if !is {
			t.Errorf("%s: its tests have no TestMain that calls alone.Main", dir)
		}
	}
	if len(dirs) < 9 {
		t.Errorf("only %d directories of tests were seen", len(dirs))
	}
}
