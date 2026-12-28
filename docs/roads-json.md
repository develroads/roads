# roads.json

What a repository says of itself, at its top. roads finds it from any directory below, and goes no higher than the one that holds `.git`.

```json
{
  "module": "github.com/develroads/iskra",
  "scopes": ["repo", "core", "ui"],
  "library": ["."],
  "gates": [
    {"name": "quiet", "record": "docs/numbers/quiet.txt"},
    {"name": "full", "command": ["moon", "run", "iskra:check-full"]},
    {"name": "fuzz", "campaign": "10m"}
  ],
  "land": ["full"],
  "program": {"package": "examples/hello", "prints": "hello, 10"}
}
```

| Field | | What |
|---|---|---|
| `module` | needed | the Go module's path. The changelog's links are made of it |
| `scopes` | needed | what a commit and a branch may name: lowercase letters and digits, dashes between |
| `library` | `["."]` | whose change asks for a changeset. A directory with all below it, or a pattern for the files of one directory: `*.go` is the top's own files |
| `gates` | for a release | what `roads release check` runs or looks at, in this order. Below |
| `land` | for a landing | the names of the gates that a branch has to pass before `roads land` moves `trunk` ([landing.md](landing.md)) |
| `program` | for a release | what a stranger builds of the module: `package` is its directory, `args` (none) what it is called with, `prints` one whole line of what it prints |
| `page` | `true` | `false`: a release gets no page on GitHub from roads |

## Gates

Each has a `name`, and one of:

| | | Passed is remembered for |
|---|---|---|
| `command` | the words of a command, run at the top without a shell | this very tree and toolchain |
| `campaign` | how long each `Fuzz` target of the module is fuzzed (`-parallel 4`) | each target: its code and seeds, what it is built from, and the files beside that, but for Markdown that it does not open |
| `record` | a committed file of raw numbers, which roads only reads | the library's code, with assembly, what it embeds here and `go.sum`: the file says which on a line of its own, `code: ` and what `roads release status` prints |

A record that names other code, or none, stops the release: the numbers are of something else. Take the code from `status --json` in the script that
measures, and measure what is committed.

Of the library's paths only what a user's program is built from counts: Go, assembly and what else Go builds a package from, but no tests, nothing in a `testdata`, and nothing in `tools/`.
`go.mod` always counts. A path that holds no such file is refused by `roads changes`, by its name: it would guard nothing. `.` alone may be empty.

## What is refused

An unknown field, a field that is there twice, a wrong type, an empty list, a name twice in a list, a comment, anything after the object. Each with
its line, and all of them at once, as far as the text can be read:

    roads.json:4: no such field: "scope"; there are module, scopes, library, gates, land, program, page. Private names never belong in this file

**No private names.** What must not become public (hosts, people, projects) never stands in this file, which is public itself. A list of
them is an unknown field like any other, and what is in it is not printed.
