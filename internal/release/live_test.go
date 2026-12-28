package release

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/develroads/roads/internal/config"
	"github.com/develroads/roads/internal/git"
)

// TestLive asks the real proxy and the real checksum log for a well-known public module, and holds them to a clone from GitHub, as Verify
// does. It only reads, and names nothing of ours: ROADS_LIVE=1 go test -run Live -v ./internal/release
func TestLive(t *testing.T) {
	if os.Getenv("ROADS_LIVE") != "1" {
		t.Skip("ROADS_LIVE=1 asks proxy.golang.org, sum.golang.org and github.com")
	}
	const module, version = "github.com/google/uuid", "v1.6.0"
	dir := t.TempDir()
	r := Repo{Root: filepath.Join(dir, "clone"), Conf: config.Config{Module: module}, Public: Go}
	_, err := git.Run(dir, "clone", "-q", "https://"+module, r.Root)
	must(t, err)
	commit, err := git.Run(r.Root, "rev-parse", version+"^{commit}")
	must(t, err)
	ours, err := r.ours(filepath.Join(dir, "ours"))
	must(t, err)
	own, err := r.fetch(dir, ours, version)
	must(t, err)
	theirs, err := r.fetch(dir, r.Public.env(filepath.Join(dir, "theirs")), version)
	must(t, err)
	var ps Problems
	r.compare(&ps, version, commit, own, theirs)
	wants(t, "live", ps)
	t.Logf("%s %s: commit %s, hash of the clone %s, of the log %s", module, version, theirs.Origin.Hash, own.Sum, theirs.Sum)
}
