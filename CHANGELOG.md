# Changelog

All notable changes to `github.com/develroads/roads`, in the shape of [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), versions by
[Semantic Versioning](https://semver.org/spec/v2.0.0.html). `v0.x.y` promises no compatibility: what breaks is marked **Breaking** and raises the
middle number.

## [Unreleased]

What is not released yet is in [.changes](.changes), a file a change.

## [0.1.0] - 2026-12-31

The first release. roads is one process for commits, branches, changesets, landings and releases, held by one program with one settings file, `roads.json`. It
stands on Go 1.27 and [iskra](https://github.com/develroads/iskra) alone, and runs on Linux, macOS and Windows; landing and releasing are done from Linux or macOS.

**This is v0**: commands and settings change with the needs of the repositories that use it.

### Added

**Every day**

- `roads commit`, `roads branch`, `roads change`, `roads changes` and `roads docs`: the rules for commits, branches, changesets, specs and investigations.
- A repository needs no specs of its own: there a feat, fix, perf or refactor says why in a body or by an issue, and a branch needs no number. `Spec: x/0001` names a spec that is kept elsewhere, and `roads docs` reads the links of every page, and the papers of several projects in one repository.

**Setting up a repository**

- `roads init` and `roads sync` write what is the same in every repository, the hooks, the forms, the workflows and the common papers, and bring it up to date without touching what the repository changed. Tools begin in `tools/go.mod`, where they belong.
- The workflow `check.yml` that `roads init` writes runs the gates of `land`, and the tests on macOS and Windows, for pull requests and `land/**`. It asks for a changeset, and names no module of the repository's owner to a proxy or a checksum log.

**Landing**

- `roads land` brings a reviewed branch into `trunk` as one commit: made apart from every checkout, passed by the gates that `land` in `roads.json` names, green on GitHub, and only then `trunk`, moved to that very commit.
- It stops at once at what waiting does not mend (nobody logged in with `gh`, no `gh`, no workflow), says a missing network when it is first seen, names a red job with its link, and tells of a pull request that is still open for what has landed, with the command that closes it.

**Releasing**

- `roads release status`, `prepare`, `check`, `tag`, `page` and `verify`: from the changesets to a signed tag, with every gate of `roads.json` passed for exactly that code, and to the proof that what Go gives everybody is what we made.
- A fuzz target that passed is remembered by its code, its seeds and the files beside them, and is not run again for a change of a README or another Markdown file that it does not open.
- `roads release check` refuses a tool in the library's own `go.mod`.

**What landing and releasing ask GitHub**

- `.github/workflows/check.yml` has to have succeeded on that very commit, with every job: another workflow's green, or a skipped one, does not pass. A cancelled one is told to be run again.
- A commit's statuses are asked beside its checks and workflows: a red one of another program blocks, an open one is waited for.
- A question that got no answer because the line dropped is asked again, twice at most. A push, a tag and a page are still sent once.

**From a private repository to a public one**

- `roads public build`, `leaks`, `addresses` and `push`: a public repository of one clean commit, made from a private one, and pushed only once `leaks` finds no private name, path, address or secret in it. What it cannot read, every picture among it, is a find too, until a person has looked at it.
- `roads public addresses --remote` reads the authors in the pull requests that origin has, and `addresses` and `push` name the setting of GitHub that a person has to look at. A push that GitHub refuses because an account hides its address (GH007) is told with what to do.

[Unreleased]: https://github.com/develroads/roads/compare/v0.1.0...trunk
[0.1.0]: https://github.com/develroads/roads/releases/tag/v0.1.0
