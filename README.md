# roads

**A pilot's checklist for your repositories.** You can fly without one, and mostly it goes well. The checklist is for the day you are tired and
forget a step.

Some mistakes in a project cannot be taken back: a version that is out stays out, and so does a private name that went out with it. Others only
cost time: a message nobody understands later, a broken `trunk`, a changelog that is written from memory. And when several people and their AI
tools work on several projects, each soon does things a little differently. roads holds one set of rules for all of them.

| When | What roads does | Without it |
|---|---|---|
| a project begins | sets up the same rules and files as everywhere | copied by hand from the last one |
| work is saved | holds the message to a form that others can read | a history nobody can follow |
| work is finished | lets it into `trunk` only once every check has passed, as one commit | a broken `trunk` |
| a version goes out | writes the changelog, signs the version, makes its page, and looks at it as a stranger would | about ten steps, and one of them forgotten |
| a private project goes public | looks through every file and message for names, addresses and secrets | the hope that none was missed |

Mostly you do not notice it: git's hooks and your AI tool run it. Where something is wrong it stops, says what, and says what to do. By hand it
looks like this:

```
$ roads change fixed 'The list no longer jumps'
$ roads land fix/ui/list-jump
$ roads release prepare
```

**Is it for you?** It is worth its place where there are several projects, releases that others depend on, or something private that must stay so. For one
small project it is too much; a few commands of git do. And it has opinions, ours: one branch called `trunk`, one commit for each piece of work, signed
versions, Go. To contribute to a project that uses roads, you do not need it.

**It is young.** What is below works, and any of it may still change. Why it is as it is: [design](docs/design.md).

## What it can do

| | |
|---|---|
| `roads commit FILE` | holds a commit's message to our grammar; for git's `commit-msg` hook |
| `roads branch [NAME]` | the same for a branch's name |
| `roads change KIND 'TEXT'` | adds a changeset, a file that says what a user notices |
| `roads changes` | is there one, where the library changed? |
| `roads land [BRANCH]` | brings a branch into `trunk` as one commit, once that very commit has passed ([how](docs/landing.md)) |
| `roads release …` | `status`, `prepare`, `check`, `tag`, `page`, `verify`: from the changesets to a version that anybody can check ([how](docs/releasing.md)) |
| `roads public …` | `build`, `leaks`, `addresses`, `push`: from a private repository to a public one that tells nothing private ([how](docs/going-public.md)) |
| `roads docs` | the links of a repository's pages, and its specs and investigations where it has them: numbers, states, headings ([how](docs/papers.md)) |
| `roads init`, `roads sync` | write what is the same in every repository, and bring it up to date ([how](docs/setting-up.md)) |

A refusal says all that is wrong at once, and what to do about each:

```
$ echo 'feat(tree): Add a tree' | roads commit -
roads commit: refused: feat(tree): Add a tree
  line 1: no such scope: "tree"
    one of repo, ui; or no brackets, for the whole repository
  line 1: the summary begins with a capital
    begin it lowercase, as an order: add, not Added
  a feat says why, and this one does not
    a sentence or two under the subject, after an empty line; or a last line that names the issue: Fixes: #42 or Refs: #42
```

`--json` gives the same as data, `--help` tells the rest. The exit code is 0 for good, 1 for refused, 2 for a line that was not understood.

## Installing it

`go install github.com/develroads/roads@v0.1.0`. It takes Go ([more](docs/setting-up.md)).

## In a repository

`roads init` sets one up. `roads.json` at its top says what is its own ([all fields](docs/roads-json.md)):

```json
{
  "module": "github.com/develroads/x",
  "scopes": ["repo", "ui"]
}
```

## Working on it

Go and [moon](https://moonrepo.dev), at the versions of `.prototools`. `moon run :hooks` once a clone, `moon run :check` before a commit. roads is
built on [iskra](https://github.com/develroads/iskra) and on the standard library.

MIT, see [LICENSE](LICENSE).
