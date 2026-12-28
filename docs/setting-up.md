# Setting up a repository

roads first.

    go install github.com/develroads/roads@v0.1.0           go version -m "$(command -v roads)" says which version it is

    roads init github.com/develroads/x --roads v0.1.0       in an empty folder, or in a repository's top
    roads sync                                              later, with a newer roads

Without `--roads` the repository pins the roads that runs, which knows its version if it was built so. `--roads` names another: a release, or `v0.0.0-<time>-<commit>`, as `go version -m` writes it.

Both write files and nothing else. Nothing is committed, sent or switched on: the hooks are git's after `.githooks/install`, once a clone, and the workflows and forms work
once they are on GitHub. Both show what they change before they write; `--dry-run` only shows.

| roads's | begun by roads, then the repository's |
|---|---|
| `.githooks/`, `.changes/README.md`, `CONTRIBUTING.md`, `SECURITY.md`, `docs/numbers/README.md`, `.github/`: two issue forms, a form for pull requests, two workflows | `roads.json`, `go.mod`, `CHANGELOG.md`, `.public-exclude` with a comment alone, `tools/go.mod` with nothing in it yet, `tools/roads/go.mod` and its sums |

Specs and investigations are a repository's own choice, and `init` begins none ([papers.md](papers.md)). A file that an older roads wrote and this one has not, such as `docs/specs/README.md`, stays, and is the
repository's from then on.

The lists of private names are none of a repository's files, and `init` makes none ([going-public.md](going-public.md)).

Not written, and told: README, LICENSE, CODE_OF_CONDUCT, `docs/release-signers`.

## The first commit

`trunk` begins with a commit that nothing can land, since there is nothing to land it on. In an empty repository:

    .githooks/install
    git add -A && git commit -m 'chore: begin'                       on trunk, this once; a session of a tool is refused, and a person does it
    git remote add origin https://github.com/develroads/x.git        made on GitHub before, empty and private
    git push -u origin trunk
    gh workflow run check.yml --ref trunk                            nothing runs on trunk by itself

From then on `trunk` moves by [`roads land`](landing.md) alone. A repository that is to be public begins otherwise: [going-public.md](going-public.md).

## Whose text it is

`tools/roads/written`, committed, has the hash of each file as roads wrote it.

| The file | `roads sync` | `roads init` |
|---|---|---|
| is as roads would write it | nothing | nothing |
| has the noted hash: nobody changed it since | brings it up to date | the same |
| has another one: it was changed here | leaves it, and says if roads has another text since | shows the difference and leaves it |
| was never roads's | leaves it | shows the difference and leaves it |
| is gone, also one that was never roads's | leaves it away, and says so | writes it |
| is new in this roads | writes it | writes it |

`roads init --take <file>` puts roads's text in place of one that is there, if the last commit has that one as it is, also where git was told to overlook it. Whether a file may be run, and by whom it is read, stays; a hook can be run.
A file is written as `<file>.roads-new` first: one of that name that is not a killed run's own stops it all. What stands below the comment at the end of `CONTRIBUTING.md` and `SECURITY.md` is the repository's own: it stays, and makes
nobody think the file was changed. A line of `written` that is not understood, such as a merge's marks, stops both.

## roads itself

It is pinned in a module of its own, `tools/roads/go.mod`, with no `replace`, so that the repository's own requirements stay clean. A newer one: `go -C tools/roads get -tool github.com/develroads/roads@v0.2.0`, then `roads sync`.

    .githooks/roads land feat/ui/0005-flex-grid                          for us: built once for each pin, into .git/roads/bin; for the repository where you stand
    go tool -modfile=tools/roads/go.mod roads change fixed 'TEXT'        for anybody with Go

Who cannot have it is not held up: with no Go, no network or, where it is a private copy, no right to read it the hooks say that they checked nothing and pass, and ask again the next day; `.githooks/roads` itself says why and ends with 69. No contributor
needs it: what the hooks hold is looked at with a pull request. Nothing else passes: a Go that is too old, a pin that does not build, another sum than `go.sum` has or a full disk stops the commit, and what is wrong is shown.
A build that was killed, or that another worktree is at, says nothing about the next.

`init`, once, and the hook that builds it ask for `github.com/develroads/roads` and what it needs, as Go is set on this machine: whom `GOPROXY` names, and
for what `GOPRIVATE` names GitHub itself, by git, and no proxy and no checksum log. Your repository's own name is asked of nobody. `sync` asks nobody anything.

`.githooks/roads` is for the checkout where you stand. In a bare repository, or inside a `.git`, there is none, and it does nothing.

## On Windows

The commands for commits, branches, changesets and papers, `init`, `sync` and `public` are tested there, with Git for Windows. Not tested are the hooks, which git runs by the `sh` that it brings, and `roads land` and `roads release`, which a
maintainer runs, on Linux or macOS. No file has a mode there, so a repository that begins on Windows tells git once that the hooks are programs, or they do nothing elsewhere:

    git add .githooks && git update-index --chmod=+x .githooks/commit-msg .githooks/install .githooks/pre-commit .githooks/reference-transaction .githooks/roads

## The workflows

`check.yml` runs the commands that `land` names on Linux, and the tests on macOS and Windows, on a pull request and on `land/**`, which is where
`roads land` waits for them. `trunk` gets the very commit that was looked at there, and nothing runs twice; by hand it runs on any branch (`gh workflow run check.yml --ref BRANCH`). It is made from `roads.json`: change that, and `roads sync`. `weekly.yml` asks govulncheck. Each action is pinned by its commit, no job may write, and
none keeps a cache. The pins come with roads, so there is no bot for them.

Before the gates it asks for a changeset, by `roads changes`, where the library differs from `trunk`.

**Private modules.** Both workflows set `GOPRIVATE` to the modules of the repository's owner, `github.com/<owner>/*`: any of them may be private, and Go's proxy and checksum log keep every name that they are asked for. GitHub's machine asks GitHub itself
for those, by git. The workflow's own token reads this repository alone, so a private module that yours needs has to be made readable there by you. On your machine `GOPRIVATE` is yours to set: `go env -w GOPRIVATE=…` with each private name, and roads
goes by it.
