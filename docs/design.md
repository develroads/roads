# Design

Why roads is as it is: what it was decided on, what is left out on purpose, and what a change has to keep. How it is used is in the [README](../README.md) and the pages it names.

1. [One tool](#one-tool)
2. [Evidence](#evidence)
3. [Refusals](#refusals)
4. [Commits and branches](#commits-and-branches)
5. [Landing](#landing)
6. [Releases](#releases)
7. [Going public](#going-public)
8. [Contributions](#contributions)
9. [Left out](#left-out)
10. [What a change has to keep](#what-a-change-has-to-keep)
11. [Sources](#sources)

## One tool

- **Rules that are copied drift.** Several repositories had the same git hooks, each a little different by then, and each its own way to release. Now a repository pins a version of roads and has one file of
  settings, `roads.json`.
- **A rule that a machine can check is checked by one.** What only a person can judge (is the reason a good one, is the claim true) is asked for in words, and no command pretends that it was done.
- **Go, and `go tool`**: who has Go has roads, at the version that is pinned, checked by Go's checksum log, on Linux, macOS and Windows, with nothing to install. Landing and releasing are a maintainer's, from Linux or macOS: on Windows nobody has tried them ([setting-up.md](setting-up.md#on-windows)). It is pinned in a module of its own,
  `tools/roads`, so that a library's requirements stay the library's.
- **What others do well is called and not rebuilt**: gitleaks for secrets, apidiff and gorelease for the API, govulncheck for known faults, git and `gh`.
- **[iskra](https://github.com/develroads/iskra) and the standard library, nothing else.** iskra is the command line and what stands on the terminal; a tool that decides what goes in should bring little that has to be trusted.
- **A file has one writer.** `tools/roads/written` has the hash of each file as roads wrote it. One that was changed in the repository is the repository's, and `roads sync` leaves it alone ([setting-up.md](setting-up.md)).

## Evidence

- **What passed is bound to the code it passed for.** A gate is remembered under a hash of all it depends on: the tree, the toolchain, and for a landing the tree of `trunk` below it. A changed line asks again,
  and for just what depends on it: ten minutes of fuzzing a target are remembered for its code and seeds, and for every file beside them, but for Markdown that it does not open. That is what makes hours of checks bearable. What a target reads elsewhere is not seen ([releasing.md](releasing.md#what-is-remembered)).
- **A number has its raw file, and the file says which code it measured.** An old one stops a release.
- **The commit is checked, not the checkout**: in a clone made for it, in an environment made for it. What lies about in a checkout, what git ignores and what a shell has set would else have a part in the answer.
- **The clone has no `origin`, on purpose.** What a gate pushes or deletes by accident, it does to the clone. That stops accidents and is no wall: a gate runs as you ([landing.md](landing.md)).
- **A check that saw nothing does not pass.** No list of private names, no workflow on GitHub, no common commit: each is a refusal with its reason, never "nothing found".

## Refusals

- **All that is wrong comes at once, and each with what to do about it.** Who mends one thing at a time asks as many times as there are faults.
- **Every refusal has a planted fault**: a line of `scripts/faults.list` takes the check out, and a test has to fail then. A check that nobody has seen fail may check nothing.
- **The variables that let something out (`ROADS_MERGE_APPROVED` and its like) stop accidents and are no approval.** A command from the shell's history does nothing without them. Approval is a person's word for this one thing.
- **0 is good, 1 is refused, 2 is a line that was not understood**; `--json` says the same as data.

## Commits and branches

- **A commit says what changed, and why.** [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/) give the first line its form. The reason is a body, or an issue that has it. Where a repository
  has its specs beside the code, a feature names the one it comes from ([papers.md](papers.md)).
- **The rule for the reason is one that a stranger meets without knowing us**: a sentence or two, or `Fixes: #42`. A number of ours is never asked of them.
- **A change that a user can notice brings a file that says so**, in `.changes/`, written by who made the change, while they know it. The changelog and the next version are made of these files. Made from
  commits, it would tell what we did and not what a user gets; and two branches do not meet in one file.
- **The library's API and the changelog have to agree.** An addition that nobody told of stops the release, and so does a break that is not called one.
- **No attribution lines on our own commits.** A contributor may name the tool that helped, and landing keeps that line.

## Landing

- **One commit for each change, on a straight `trunk`.** Its history is then the history of the project, `git bisect` stops at a change and not in the middle of one, and one revert takes a change back.
- **What was checked is what lands: the very same commit.** A merge made after the checks is a new commit that nobody has looked at. So the squashed commit is made first, passes the gates and GitHub on a branch
  of its own, and `trunk` moves to it, if it has not moved meanwhile.
- **Landed is what `trunk` has, and not what its history says**: a revert ends it. Where that is not certain, roads refuses and deletes nothing.
- **A merge driver of this machine has no say.** One may keep one side and lose the other, and nobody would see it.
- **Nothing is deleted that is nowhere else**: a file that no commit has, a submodule's commit that only one worktree has, a branch that has moved since.

## Releases

- **For a library the tag is the release.** Go's proxy keeps what it was first given, and its checksum log makes everybody get the same. A tag cannot be moved or taken back, so all that can be refused is refused before it.
- **The log proves that all get the same, not that it is ours.** `roads release verify` compares its hash with the one computed from our own tree, and builds a stranger's program of it.
- **Nothing private is told to the proxy.** It keeps every name it is asked for, so what this machine says of proxies and private modules holds for roads too, and that a module is public has to be seen by a git that has no login: one
  program's word is not enough.
- **A tag is signed**, by a key in `docs/release-signers`. Go asks for no signature. It helps who looks into a repository, and it stops a tag made by a machine that has the push but not the key.
- **The page on GitHub is made at once**, since only then is it frozen there.
- **Green comes before the tag.** A workflow that checks a tag and deletes a bad one is too late: the proxy may have it.

## Going public

- **The public repository begins with one clean commit** and never shares one with the private one: a name in an old commit is public with the first push, whatever the newest tree has ([going-public.md](going-public.md)).
- **What must not be public is never written in the repository**, not in its settings either. The lists are outside, and without them nothing is pushed.
- **What the scanner cannot read is a find.** Every picture is one, until a person has looked at it. It is accepted by its content's hash.
- **The list of names proves itself before each look**: every name is hidden in texts and has to be found.

## Contributions

- **A fix, a test or a better sentence is just sent; new API has an accepted proposal first**, so that nobody's work is thrown away.
- **AI is welcome, by the same rules for everybody**: who sends a line has read it, can explain it and answers for it. It is after the Go project's policy. What counts is what holds a line, and not who typed it. How it is
  said to contributors is in [CONTRIBUTING](../CONTRIBUTING.md).
- **A security report gets a first answer within 14 days**, which is what OpenSSF's passing badge asks. For issues no time is named: a promise that is not kept is worse than none.
- **The Scorecard will stay low in places**, such as review by a second person: a small project has none, and we do not play for points.

## Left out

Not missing by oversight:

- **Signed provenance (SLSA, Sigstore).** For a library without binaries nobody can check anything with it that the checksum log does not say already. If a tool of ours ships binaries, it comes.
- **A changelog made from commits**, for the reason above.
- **Merges with two parents, and landing by rebase.**
- **A landing where GitHub runs no workflow**: green is asked for and never assumed.
- **Second major versions (`/v2`)**: refused until one is needed.
- **Tests that talk to the network**, but for `TestLive`, which has to be asked for.

## What a change has to keep

| What | The bound | Held by |
|---|---|---|
| what is imported | iskra and the standard library | `TestImports` |
| every refusal | a fault that takes it out is caught | `scripts/faults`; `moon run :faults-all` before a release; `:faults-whole`, by hand, after a change of what plants them |
| bytes from outside (messages, settings, papers, changesets, logs) | no crash, and nothing of theirs is printed but through `safe` | a `Fuzz` target for each reader |
| a commit's wait in the hook | 25 ms; 23.6 measured | by hand, [numbers](numbers/hooks.md) |
| ways to hide a private name | 69 of 77 found or told as not read; the other 8 are named in [going-public.md](going-public.md) | `TestAttacks`, [numbers](numbers/public.md) |
| the network | no test asks it | `internal/alone` |

A bound is a ceiling and not a goal.

## Sources

**In the code**: nothing of others is copied into it. The files that `roads init` writes name GitHub's actions, which run under their own licences. The first shape of the hooks, the release commands and the
leak check comes from our own earlier repositories.

**Written from their published descriptions**: [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/) (CC BY 3.0), [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) (MIT), whose kinds of change are ours,
[Semantic Versioning](https://semver.org) (CC BY 3.0), [Go's modules](https://go.dev/ref/mod) and their checksum log, and git's own documentation.

**After**: the rules for AI follow the [Go project's](https://go.dev/blog/llm-era) of 14 December 2026, in our words. That a file a change makes the changelog is Go's way (`doc/next`) and
[changie](https://github.com/miniscruff/changie)'s.

**Read for how they work, no code or text taken**, in December 2026:

- how they release and take contributions: Go, age, Bubble Tea, Caddy, cobra, cosign, GitHub's `gh`, go-cmp, GoReleaser, Hugo, jj, k6, River, sqlc, Tailscale, templ, Terraform and zap;
- how they speak of AI: Go, Ghostty, jj, LLVM, Sigstore and sqlc;
- tools for a part of this: [Knope](https://github.com/knope-dev/knope), [cocogitto](https://github.com/cocogitto/cocogitto), [convco](https://github.com/convco/convco), [lefthook](https://github.com/evilmartians/lefthook);
- on trust: Filippo Valsorda's writing on Go's supply chain, Geomys' [Standard of Care](https://geomys.org/standard-of-care), OpenSSF's [Scorecard](https://github.com/ossf/scorecard) and
  [best practices](https://www.bestpractices.dev), GitHub's documentation.
