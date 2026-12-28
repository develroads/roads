# Changesets

What changed since the last release, a file a change. A release makes its section of [CHANGELOG.md](../CHANGELOG.md) of them, finds its version by
them, and takes them away. `roads changes` asks for one where the library differs from `trunk`.

    roads change fixed 'A key typed while a dialog closes is no longer lost.'
    roads change --breaking changed '`List.Item` returns a style too.'

(`.githooks/roads change …` runs the one that is pinned. Without it, write the file by hand.) A file is

    ---
    kind: added
    ---

    `ui.Tree`: rows that open and close.

`kind` is what [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) has: added, changed, deprecated, removed, fixed or security. `none`
is for what no user can notice (a comment, a tidier function): its text says why, and is not printed. `breaking: true` marks what
makes a program change or behave otherwise; `removed` always does. Links are whole `https://` addresses: the text is read on the release's page too.

| | before v1.0.0 | after |
|---|---|---|
| breaking, or removed | minor | a new module path, `/v2`: the tool stops |
| added, deprecated | minor | minor |
| changed, fixed, security | patch | patch |

Write for who uses it, not who works on it: what they can do now, or what no longer happens to them. `release.md` is the release's own words
above its lists, and may be missing.
