# Releasing

A release is a signed tag `vX.Y.Z` on `trunk` and nothing else: Go's proxy and its checksum log take it from there, and keep it. It cannot be
moved or taken back, so everything that can be refused is refused before it, and all of it at once.

| | Command | What it does |
|---|---|---|
| 0 | `roads change KIND 'TEXT'` | with every change of the library, long before |
| 1 | `roads release status` | the next version and its changelog, and which gates are passed for this code. Changes nothing, asks nobody |
| 2 | `roads release prepare` | a branch in a worktree of its own, with one commit: the changelog's section, the changesets gone |
| 3 | read `CHANGELOG.md` there | words are what no tool checks. A fresh reader gets this tree alone, and reads every claim in it |
| 4 | `roads release check vX.Y.Z` | there: the API, `go.mod`, known faults, the program, then the gates. May take hours, and may be stopped |
| 5 | `roads land` the branch | squashed, as any other ([landing.md](landing.md)). The tree stays the same, and so what was checked holds |
| 6 | GitHub is green on that commit, `check.yml` with it | `roads land` has waited for it. A commit that came onto `trunk` in another way, such as the first: `gh workflow run check.yml --ref trunk`, which plants every fault, since there is nothing there that a branch touched |
| 7 | `roads release tag vX.Y.Z` | shows what it would do, and what stands in the way |
| 8 | **a maintainer's word for that version** | in their own words, asked for this time |
| 9 | `ROADS_RELEASE_APPROVED=vX.Y.Z roads release tag vX.Y.Z` | signs, checks the signature, pushes the tag, makes the page |
| 10 | `roads release verify vX.Y.Z` | is what everybody gets what we made? |

`check` looks at the last commit, in a clone of its own: what git ignores, what it was told to overlook and what lies about in the checkout is not there.
A gate finds an environment made for it: `PATH`, `HOME`, `USER`, `LOGNAME`, `TMPDIR`, `GOMAXPROCS`, Go's directories, its proxies and the names it keeps from them. `GOFLAGS`,
`GOWORK`, git's settings and any other variable of this shell stay out. A gate that needs one sets it itself. Which programs `PATH` leads to is this machine's affair.

A tag, a page and a landing leave through one function, `send` in `internal/release/tag.go`. It asks everything again right there, and reads back what origin or GitHub then has.

**The variable is no approval.** It stops accidents: a command from the shell's history, a script that ran on. Who sets it without a maintainer's word
has released without approval.

## What the version has to agree with

The changesets decide it: before v1.0.0 what breaks or is added is a minor version, all else a patch. Then the API has its say. `apidiff` compares
this checkout with the module as Go makes it of the last release's tag, and

- each name that is new has to stand in the release's section, and wants a minor version;
- each name that went or changed has to stand in one of its **Breaking** entries, and is refused from v1.0.0 on.

`prepare` asks this before it makes a branch, and `check` again. A version passes none over, and does not retract itself. A second major version (`/v2`) is refused: roads
cannot release one yet. A command's behaviour is no API: nothing sees that change but the gates and a reader.

## What the repository needs

- **`roads.json`**: `gates` and `program` ([roads-json.md](roads-json.md)).
- **`tools/go.mod`**, a module of its own, with apidiff, gorelease and govulncheck, pinned: roads calls those and brings none. `roads init` begins the file. Where there is none, first
  `mkdir -p tools && go -C tools mod init <the module>/tools`: without it Go puts the tools into the library's own `go.mod`, in silence, and asks what they need of everybody who uses the library. `check` refuses that.

      go -C tools get -tool golang.org/x/exp/cmd/apidiff golang.org/x/exp/cmd/gorelease golang.org/x/vuln/cmd/govulncheck

- **`docs/release-signers`**: who may release, a line each, an address and a public SSH key, as `ssh-keygen` has it. The addresses are also the only
  ones that a tag and its commit may carry: they are public for good. A key signs for the
  address on its line and no other, and is judged by the day it is used: a `valid-before` that has passed stops `verify` of an old version too. An address that GitHub writes (`noreply@github.com`, for a merge there) is one more
  before a comma.

      1234+name@users.noreply.github.com namespaces="git" ssh-ed25519 AAAA…

- **an origin** that is the module's own repository on GitHub, by the address that a push goes to once git's `insteadOf` and `pushInsteadOf` have rewritten it: any other,
  such as an archive, is refused. **`gh`**, logged in.

**GitHub's answer** is three: the workflows of that commit, its checks, and its statuses, which other programs give. All of a kind have to be there, done and not red, and at least one check good.
**`.github/workflows/check.yml` has to have succeeded on that very commit**, each of its jobs with it, by a push or by hand: another workflow that is green has not run the gates, a skipped one has looked at nothing, and a
pull request's looks at a merge that GitHub made. A job that may be left out belongs in a workflow of its own. For a commit that came onto `trunk` in another way: `gh workflow run check.yml --ref trunk`. A list
that is empty is no yes: GitHub has checks before it lists their workflow. `check` does not ask: the commit that it looks at is nowhere but here. `land` and `tag` do.

**A private repository** has `"page": false` in `roads.json`: `GOPRIVATE` names its module, and neither a page nor `verify` is for it. Its signed tag is the whole release, and who may read the repository
checks that by hand ([how](#how-anyone-can-check-a-release)).

## Whom it asks

| | |
|---|---|
| `status` | nobody |
| `prepare` | origin: its tags and `trunk`. Where there is a release before, that one from origin too, for apidiff; what it needs, and apidiff itself, as this machine's Go is set up |
| `check` | the same for the release before; then gorelease, which asks the proxies of this machine's Go, and govulncheck, which asks `https://vuln.go.dev` or what `GOVULNDB` says; and whom a gate of yours asks |
| `tag`, `page` | origin, and `github.com` by `gh` |
| `verify` | origin, `github.com` by `gh`, a stranger's git at GitHub, and then Go's proxy and checksum log |

Each says so before it asks. Go's proxy and its log keep every name they are asked for, so `verify` asks nothing of them

- where `GOPRIVATE`, `GONOPROXY` or `GONOSUMDB` match the module, or one that it needs. `page` and `tag` refuse such a module as well, unless `"page"` is `false`;
- where `GOPROXY` does not come to `https://proxy.golang.org` (Go reads the list from the left, and nothing after the first `off` or `direct` counts), or `GOSUMDB` is another than `sum.golang.org`: who has shut or changed them has said so. The refusal has the words that let it out for one command;
- until a git with no login and no settings has found the tag at GitHub, beside `gh`'s word that the repository is public. Either of them missing, silent or of another mind is a refusal.

`GIT_ALLOW_PROTOCOL` without `https` shuts `gh` and that git too, and `HTTPS_PROXY` and its like hold for all of them.

## What is remembered

In `.git/roads/release/`, for every worktree and never committed, under a hash of all that it depends on: a command under the whole tree and the
toolchain, a fuzz target under the code of its own package and of those it is built from, its seeds and `testdata`, `go.mod`, `go.sum`, the time and the toolchain, a whole check under
the version, the tree and the toolchain. All of them under roads' own code as well: another roads asks again.

Every other file beside that code counts as well, whether the target reads it or not. The one exception is Markdown, a README or a changelog, that is neither embedded nor in `testdata`: it is left out where the target opens no file but such as end, where
they are named, in something else (`name + ".txt"`). roads follows what can run with the target by its names: the target itself, `TestMain`, every `init` and every variable's value, and what those call, in packages of others too. Whatever else opens a file, by a
name from the environment, the arguments, the fuzzed value or anywhere, lists a directory, starts a program or is written in another language makes all Markdown there count.

Not seen, and so not asked again, is a change of: a file in a directory that has no package of the target in it, but for its own `testdata`; a program or a setting of this machine; and Markdown that is opened in a way whose name does not tell, by a number of the
system or through a package of Go's own that opens files under another name than the usual.

## Where it stops halfway

| | |
|---|---|
| `prepare` | what it had begun is taken away again. If the machine died, the next run says which worktree and branch to take away |
| `check` | run it again: what passed is not run twice. An input that failed a fuzz target stays in `testdata/fuzz`: commit it with what mends it |
| two runs of `tag` at once | one tag and one page come of it. The other run says what it found |
| `tag`, not signed as it must be | the tag is taken away again, nothing was pushed |
| `tag`, not pushed | run it again: it goes on with the tag it signed. One that is not, to the byte, what it would make itself is refused |
| `tag`, and it is not known whether origin has it | keep the tag, and run `roads release tag vX.Y.Z` once origin answers: it says whether the version is out |
| `tag` in a clone that is behind | it says so, and nothing of a tag that is there already: `git pull --ff-only`, and again |
| `tag` of a version that is out | it says so, wherever `trunk` is by now. It names a tag to delete only where that is wrong, and is not at origin |
| `tag`, no page | `roads release page vX.Y.Z`, with the same variable |
| a fault found after `prepare` | mend it on `trunk`, take the prepared branch away, prepare again |
| a fault found after `tag` | the next version, with a `retract` line in `go.mod` that says why. Never a moved tag |

## What verify proves

- The version in Go's proxy came from the commit of our tag, which is signed by a key that `trunk` names, and is on `trunk`.
- The hash in Go's checksum log, whose signature and tree Go itself checks, is the one that Go computes from **our own clone** of that tag.
- In an empty module cache, without this machine's Go settings, a program of another module gets that version and prints what it should.

Each question may take ten minutes, and what is asked is printed. One that the line has lost (a timeout, a dropped or empty connection, GitHub's own 5xx, told by `gh` or by git) is asked of GitHub again in silence, after 2 seconds and after 5 more, and only then is it refused. That goes for questions
alone: a push, a tag and a page are sent once.

What this machine's settings say of the proxy, the log and the module is looked at before anybody is asked, and refused there. What GitHub says of the repository, and what the tag's `go.mod` needs, can only be known
once origin and GitHub have answered: that is refused before the proxy and the log are asked ([whom it asks](#whom-it-asks)). Once a module is public, take it out of `GOPRIVATE` by naming the private ones one by one.

## How anyone can check a release

    git clone https://github.com/develroads/roads && cd roads
    git -c gpg.ssh.allowedSignersFile=docs/release-signers verify-tag vX.Y.Z
    git cat-file tag vX.Y.Z | head -4      # and the name in it is that version's
