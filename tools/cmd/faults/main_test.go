package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestMain: no test here finds a way out of this machine (internal/alone).
func TestMain(m *testing.M) {
	os.Setenv("GIT_ALLOW_PROTOCOL", "file")
	os.Setenv("GOPROXY", "off")
	code := m.Run()
	os.RemoveAll(begun)
	os.Exit(code)
}

// TestListed: a fault that wants the whole package is judged, and one whose test is not there is refused, beside others that are.
func TestListed(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"go.mod": "module x\n\ngo 1.27\n", "x.go": "package x\n\nconst A = 1\n",
		"x_test.go": "package x\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) {\n\tif A != 1 {\n\t\tt.Error()\n\t}\n}\n\nfunc FuzzB(f *testing.F) { f.Fuzz(func(*testing.T, []byte) {}) }\n",
	}
	for name, s := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for tests, good := range map[string]bool{"": true, "TestA": true, "A|FuzzB": true, "TestA/(one|two)": true, "Gone": false, "TestA|Gone": false, "Gone/one": false} {
		if err := listed(dir, ".", tests); (err == nil) != good {
			t.Errorf("%q: %v", tests, err)
		}
	}
	if err := listed(dir, "./gone", "TestA"); err == nil {
		t.Error("a package that is not there")
	}

	// the whole of it, from a list whose fault names no test
	list := filepath.Join(dir, "list")
	see := func(s, want string) {
		t.Helper()
		if err := os.WriteFile(list, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		all, err := read(list)
		if err != nil || len(all) != 1 {
			t.Fatal(all, err)
		}
		clean := filepath.Join(t.TempDir(), "clean")
		if err := copied(dir, clean); err != nil {
			t.Fatal(err)
		}
		if _, got, _, err := plant(clean, dir, all[0], "", true); err != nil || got != want {
			t.Errorf("%q: %s, %v", s, got, err)
		}
	}
	see("file x.go .\n- A = 1\n+ A = 2\n", "caught")
	see("file x.go .\n- A = 1\n+ A = 2 - 1\n", "survived")
	files["x_test.go"] = strings.Replace(files["x_test.go"], "t.Error()", "panic(1)", 1)
	if err := os.WriteFile(filepath.Join(dir, "x_test.go"), []byte(files["x_test.go"]), 0o644); err != nil {
		t.Fatal(err)
	}
	see("file x.go .\n- A = 1\n+ A = 2\n", "caught by a panic")
	files["x_test.go"] = strings.Replace(files["x_test.go"], "panic(1)", "t.Error()", 1)

	// a test that fails since the disk is full says nothing of the fault
	full := strings.Replace(files["x_test.go"], "t.Error()", "t.Error(\"write x: no space left on device\")", 1)
	if err := os.WriteFile(filepath.Join(dir, "x_test.go"), []byte(full), 0o644); err != nil {
		t.Fatal(err)
	}
	clean := filepath.Join(t.TempDir(), "clean")
	if err := copied(dir, clean); err != nil {
		t.Fatal(err)
	}
	if _, got, _, err := plant(clean, dir, fault{file: "x.go", pkg: ".", at: -1, old: "A = 1", new: "A = 2"}, "", true); err == nil || !strings.Contains(err.Error(), "NOT JUDGED") {
		t.Errorf("a full disk: %q, %v", got, err)
	}
}

func TestTouched(t *testing.T) {
	all := []fault{{file: "main.go", pkg: "."}, {file: "in/a/a.go", pkg: "./in/a"}, {file: "in/b/b.go", pkg: "./in/b"}, {file: "in/a/a.go", pkg: "./in/b"}, {file: ".hooks/x", pkg: "./in/a"}}
	deps := map[string][]string{".": {"in/a", "in/b", "."}, "in/a": {"in/a"}, "in/b": {"in/a", "in/b"}, "tools/cmd/faults": {"tools/cmd/faults"}}
	old := append(slices.Clone(all), fault{file: "gone.go", pkg: "."})
	for changed, want := range map[string]string{
		"": "", "README.md": "0", "in/a/a_test.go": "01234", "in/b/b.go": "023", ".hooks/x": "04", "docs/x.md": "0", "in/a/testdata/d/x": "01234",
		"tools/cmd/faults/main.go": "01234", "tools/cmd/faults/main_test.go": "", "tools/go.mod": "01234", "scripts/faults": "01234", "go.sum": "01234", "scripts/faults-bench": "0",
	} {
		got := touched(all, old, strings.Fields(changed), deps)
		for i, f := range all {
			if slices.Contains(got, f) != strings.Contains(want, string(rune('0'+i))) {
				t.Errorf("%s: %+v: wrongly in or out", changed, f)
			}
		}
	}

	// what the list has got since is planted, and what it had is not
	more := all[2]
	more.tests = "Other"
	if got := touched(append(slices.Clone(all), more, fault{file: "docs/x", pkg: "./in/a", old: "a"}), old, nil, deps); len(got) != 2 || got[0] != more || got[1].old != "a" {
		t.Errorf("%+v", got)
	}
}
