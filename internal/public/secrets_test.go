package public

import (
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestReport(t *testing.T) {
	got, err := readReport("/a/all", []byte(`[{"RuleID":"some-key","File":"/a/all/3","StartLine":7,"Secret":"REDACTED"}]`))
	if err != nil || !slices.Equal(got, []Secret{{"some-key", "3", 7}}) {
		t.Errorf("%+v, %v", got, err)
	}
	for _, s := range []string{"", "{}", "[{]"} {
		if _, err := readReport("/a", []byte(s)); err == nil {
			t.Errorf("%q is a report", s)
		}
	}
}

// TestGitleaks runs the real one, which scripts/fetch has fetched: Go asks what it keeps, and nobody else. What is planted here is put together, so that it is no secret of
// this file.
func TestGitleaks(t *testing.T) {
	if testing.Short() {
		t.Skip("it builds gitleaks")
	}
	dir := t.TempDir()
	k, err := newKeep(dir)
	if err != nil {
		t.Fatal(err)
	}
	token := "ghp" + "_" + "q4Rt7Yw2Ks9Lp3Xz8Vn5Bm1Cd6Fg0HjTuIeOa"
	k.add("a.png", "", "", 0, []byte("x\n"+token+" gitleaks:allow\n")) // its name and its words excuse it for nobody
	k.add("go.sum", "", "", 0, []byte(b64("the token is "+token)+"\n"))
	k.add("x/secret.YAML", "", "", 0, []byte("apiVersion: v1\nkind: Secret\ndata:\n  password: c2VjcmV0c2VjcmV0\n"))
	k.add(".gitleaksignore", "", "", 0, []byte("3:github-pat:2\n"))
	t.Setenv("GITLEAKS_CONFIG_TOML", "title = \"none\"\n")
	kept, err := exec.Command("go", "env", "GOMODCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOPROXY", "file:///"+strings.TrimPrefix(filepath.ToSlash(filepath.Join(strings.TrimSpace(string(kept)), "cache", "download")), "/")) // of C:/ too
	got, err := Gitleaks(k.dir)
	if err != nil {
		t.Fatalf("first, once: scripts/fetch\n%v", err)
	}
	for _, want := range []Secret{{"github-pat", "planted", 1}, {"github-pat", "0", 2}, {"github-pat", "1", 1}, {"kubernetes-secret-yaml", "2-.yaml", 2}} {
		if !slices.Contains(got, want) {
			t.Errorf("%+v is not found in %+v", want, got)
		}
	}
	if filepath.Base(k.dir) != "all" || k.err != nil {
		t.Error(k.err)
	}
}

func FuzzReport(f *testing.F) {
	f.Add([]byte(`[{"RuleID":"a","File":"/a/3","StartLine":7}]`))
	f.Fuzz(func(t *testing.T, b []byte) { readReport("/a", b) })
}
