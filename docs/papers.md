# Specs and investigations

Two kinds of paper that `roads docs` reads, for a repository that has them. None is asked for: where there are none, only links are checked.

| | Answers | Where | When |
|---|---|---|---|
| **Spec** | what do we build, and how do we know that it is done? | `docs/specs/NNNN-slug.md` | the API grows, it takes several steps, or it is hard to undo |
| **Investigation** | what is true? | `docs/research/NNNN-slug.md` | we would otherwise guess |

A fault needs neither: an issue or a clear commit, a test and a changeset. When in doubt, the smaller thing.

Each kind counts from `0001`, in four digits, and a number is never used twice.

## A spec

    Status: proposed → approved → building → built
                    ↘ dropped (with the reason)          any → overtaken by NNNN

Its headings, in this order: Summary, Why, Goals (and what it is not), Design, Gates, Steps, Open questions, Sources, Log. They are asked of one that is *proposed* or *approved*. Gates are fixed before
building, each a test or a number. Every open question brings a recommendation.

## An investigation

    State: open → answered (and by what)          any → overtaken by NNNN

The question and what each answer would lead to; the method; the findings, each with its source and *confirmed*, *estimated* or *unverified*; the answer; what is open. A rule for passing is written before a
measurement.

## Where they are

| The repository has | `roads docs` reads | `roads commit` and `roads branch` ask |
|---|---|---|
| a paper in `docs/specs` (a README alone is none) | those papers, and the links of every other page | a feat, perf or refactor for its reference: `Spec: 0001`, `Refs: #42` or `Fixes: #42`; a fix for nothing: its subject is enough; a branch for `0001`, `i42` or `xxx` |
| none of them | the links of its pages | a feat, fix, perf or refactor for its reason: a body, `Refs: #42` or `Fixes: #42`. A branch's number may be left out |
| no `go.mod` and no papers in `docs/`: papers of several projects, a directory each | `<project>/specs`, `<project>/research`, whose numbers count per project, and the links of the pages beside them | as where there are none |

`Spec: 0001` is of the repository itself. `Spec: x/0001` points to the paper of a project `x` that is somewhere else. It is never asked for, and only its form is checked: `roads` does not know where that is, and
who reads the commit may not be able to open it. So the commit's own body says why, always.
