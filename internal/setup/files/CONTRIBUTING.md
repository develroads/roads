# Contributing to @NAME@

**A fix, a test or a better sentence: just send it.** New API or behaviour: an accepted [proposal](https://github.com/@REPO@/issues/new/choose) first, so that nobody's work is thrown
away. Every issue gets an answer; we name no time.

What we ask of a pull request:

- a test that fails without the change;
- if a user can notice it, a sentence that tells them, as a file in `.changes/` ([how](.changes/README.md)), or in the pull request, and we make the file;
- `go test ./...`.

A commit that adds, mends or speeds something up says why: a sentence or two under its subject, or a last line that names the issue, `Fixes: #42` or `Refs: #42`. Nothing checks a pull request's title or its branch's name: what lands is one commit, and its message we write from yours. A pull request lands as one commit with your name on it.

An issue holds one problem: the version, and the smallest program that shows it. A proposal says what you could not do, seen and not imagined. An issue that waits for
an answer of yours closes after 14 days, and opens again with one.

## AI

AI is welcome, by the same rules for everybody: you have read every line and can explain it; you write the description and the answers yourself; you answer for what you send.
No agents that act alone. What ignores this is closed without review. You may name the tool that helped, in the pull request or as a trailer (`Assisted-by:`,
`Co-Authored-By:`); we keep that line.

We build with AI tools and welcome contributions made with them. What counts here is not who typed a line but what holds it: a test that fails without it, a number with its raw data, a fuzz target for every
parser, a release that can be checked from end to end. A maintainer decides what goes in and answers for it.

## For who works here

`.githooks/install`, once a clone, installs git's hooks, beside any you have. They hold a branch to `<type>/<scope>/<slug>`, such as `fix/repo/i42-lost-key` (a number before the slug is asked for only where specs are in `docs/specs`), and a commit to
[Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/), and say what is wrong and what to do. None of this is asked of a pull request: where the hooks' tool, roads, cannot be had, they say so and let you go on. `.githooks/roads land <branch>` brings a reviewed branch into `trunk`, as one commit.

Vulnerabilities: [SECURITY.md](SECURITY.md), never an issue. Your contribution is under this repository's licence, by GitHub's own terms; there is nothing to sign.

<!-- roads writes what is above. What is this repository's own goes below, and roads leaves it alone. -->
