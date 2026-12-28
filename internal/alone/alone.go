// Package alone keeps tests to this machine, for tests alone. Every package of tests begins by Main or lab.Main (TestAlone holds it), and what the
// tests start finds no way out by git, by Go or by a program that heeds a proxy's address. TestLive alone gets out, where ROADS_LIVE=1 asks for it.
package alone

import (
	"os"
	"strings"
	"testing"
)

// nowhere is a proxy that nobody is.
const nowhere = "http://127.0.0.1:9"

// shut is what git, Go and all who ask by HTTP find set. This machine itself may be asked: a test's own server.
var shut = [...][2]string{
	{"GIT_ALLOW_PROTOCOL", "file"}, {"GIT_SSH_COMMAND", "false"}, {"GIT_TERMINAL_PROMPT", "0"},
	{"GOPROXY", "off"}, {"GONOPROXY", "none"},
	{"HTTP_PROXY", nowhere}, {"http_proxy", nowhere}, {"HTTPS_PROXY", nowhere}, {"https_proxy", nowhere}, {"ALL_PROXY", nowhere}, {"all_proxy", nowhere},
	{"NO_PROXY", "localhost,127.0.0.1"}, {"no_proxy", "localhost,127.0.0.1"},
}

// Main is for TestMain.
func Main(m *testing.M) {
	Shut()
	os.Exit(m.Run())
}

// Shut shuts the ways out, for this process and all that it starts. A test's own program that a test starts again stays as that test has set it.
func Shut() {
	const done = "ALONE_IS_SHUT"
	if os.Getenv("ROADS_LIVE") == "1" || os.Getenv(done) != "" {
		return
	}
	os.Setenv(done, "1")
	for _, kv := range shut {
		os.Setenv(kv[0], kv[1])
	}
}

// Closed takes from git what the lab has left it, for a test of what is refused then.
func Closed(t *testing.T) { t.Setenv("GIT_ALLOW_PROTOCOL", "none") }

// Local lets git ask by HTTP too, for a test's own server: whatever is not this machine is behind the proxy that nobody is.
func Local(t *testing.T) { t.Setenv("GIT_ALLOW_PROTOCOL", "http") }

// Free frees the test of what a git hook or an agent around it has set, and of this machine's settings of git. The ways out are shut after it too.
func Free(t *testing.T) {
	t.Helper()
	for _, e := range os.Environ() {
		if k, _, _ := strings.Cut(e, "="); strings.HasPrefix(k, "GIT_") || strings.HasPrefix(k, "ROADS_") || k == "SSH_AUTH_SOCK" || k == "CLAUDECODE" {
			t.Setenv(k, "")
			os.Unsetenv(k)
		}
	}
	for _, kv := range append(shut[:], [2]string{"GIT_CONFIG_GLOBAL", os.DevNull}, [2]string{"GIT_CONFIG_NOSYSTEM", "1"}) {
		t.Setenv(kv[0], kv[1])
	}
}
