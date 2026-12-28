# Going public

How a private repository of ours becomes a public one that tells nothing private ([why](design.md#going-public)). The public
repository begins with one clean commit. The private one stays as the archive; the two never share a commit.

| | |
|---|---|
| `roads public build COMMIT --dir DIR` | in the private repository: makes the public one, in a new directory |
| `roads public leaks [COMMIT]` | looks for what may not be public, in all that a push of the commit would send |
| `roads public addresses [COMMIT]` | holds every author's, committer's and tagger's address to those that may be public; with `--remote` also those in the pull requests that origin has |
| `roads public push` | sends `trunk` to the module's repository on GitHub, if all of the above holds |

Nothing but `push` sends anything, and `push` and `addresses --remote` ask origin. (`leaks` lets Go fetch gitleaks the first time, which says nothing of ours.)

## The private lists

They stand outside every repository, in `~/.config/roads/private`, or where `ROADS_PRIVATE` says, an absolute path. A list that is missing,
empty or inside the repository is a refusal, never "nothing found". They are UTF-8, a thing a line, and a line that begins with `#` is a comment.

**`names.txt`**, needed: what must not become public: people, projects, customers, hosts. A line is one name and nothing behind it:

    # found in any spelling: Kestrel, kes-trel, myKestrelApp, késtrel, over a line's end
    kestrel
    # with = only as a word of its own: wren, wren_x, theWren, wren2, and neither wrench nor wrens
    =wren
    # with ! thought of, and no private name: nothing is looked for
    !ordinary

A name of two words is written `ana-kestrel`, which finds it with a blank too. A name in another script or in two spellings is a line for each: `Đorđe` is found as
Dorde, and not as Djordje or Ђорђе. Whatever else a line holds, a comment behind the name or a second one, it is refused by its number: it would find nothing.
**The list proves itself**: before anything is looked at, every name is hidden in six short texts and has to be found in each (as it stands, in capitals, behind
`\n`, in base64, in hex, in base64 of UTF-16).

**`addresses.txt`**, needed: the addresses that may be public, one a line, alone or as `Name <address>`. The first with a name is who the clean
commit is by. GitHub's no-reply addresses may always be public. An address that is on the private repository's commits never may, listed or not.

**`<repository>.accept.txt`**, if there is one: finds that are chance, each looked at by a person, as `leaks` prints them at a terminal.

    name docs/birds.md kestrel 2
    address internal/mail/ x@mail.example 1
    image docs/logo.png 587be6b4c3f93f93c489c0111bba5596147a26cb

`KIND FILE WHAT COUNT`: the count is exact, and one more or one less is a find again. Of what nobody has read (`image`, `archive`, `compressed`, `unreadable`, `too-big`,
`no-file`) it is `KIND FILE HASH`: that content is accepted, and no other that takes its place. FILE is a pattern, or a directory with its `/`.

This machine's user, its name, and the addresses on the private repository's commits are looked for without any list. They are no find where they are a part of what the project publishes of itself: who has the repository, by the module's path, and
the addresses in `addresses.txt` that may be public, with the names that stand there: one of a single word only beside its address, since `ssh wren@buildhost` is somebody's account whoever is listed as Wren. A path of this machine is a find all the same. Its names are those that somebody gave it (on a Mac `scutil`'s ComputerName, LocalHostName and
HostName, elsewhere `/etc/hostname`). What a network calls it for the moment is not looked for where it has one of its own: that is another in each place, and one run would find what the next does not. A name such as
MacBook Pro, linux or server, which thousands have, is none. A straight and a curly apostrophe are one. A name of this machine of four letters or fewer, or of its user of two, stands in too many other words to be looked for: `leaks` and
`push` say how many there are, and `=name` in `names.txt` finds it as a word of its own.

`leaks` ends with the directory of the repository that it looked through: of the two, it is the one where you stand, also by `.githooks/roads` of the other. roads' own address, `github.com/develroads/roads`, is no
find: roads writes it into every repository itself.

## What stays private

`.public-exclude`, at the private repository's top and committed: a file or a `directory/` a line. Each line has to name something: a file that was
renamed would else become public. Left out always, listed or not, in capitals or not: `CLAUDE.md`, `CLAUDE.local.md`, `.claude/` and the list itself. Whatever
another tool has written into the repository, notes such as `AGENTS.md` or a folder of its own, needs a line. Where nothing else stays private the file still has to be there, with a comment.

## The way

    roads public build trunk --dir ../kite-public --date 2026-12-24     nothing uncommitted, or it is refused
    cd ../kite-public
    roads public leaks
    roads public addresses
    git remote add origin https://github.com/develroads/kite.git        a maintainer makes it first: empty, and private
    roads public push                                                   shows what it would do, and what is in the way
    ROADS_PUBLIC_APPROVED=<the commit's first 12 characters> roads public push

The variable stops accidents. **It is no approval.** The approval is a maintainer's own word for this push, asked for each time.

- With the same `--date` the same commit comes out, on any machine. Its time is midnight in UTC, unless `--date` gives a moment: the time of day and its zone
  tell when and where somebody works. **Every later commit tells both again**, and `leaks` says nothing of it: `TZ=UTC git commit` hides the zone.
- `build` notes in the new repository's own settings of git (`roads.private`) where the private one is. No push takes that along. `leaks` asks
  there for the names of files that stay private and for its commits, and `push` refuses without it. Another clone of the public repository needs it once:
  `git config --local roads.private <directory>`.
- **Before the first pull request or merge on GitHub in public**, a person looks at <https://github.com/settings/emails>, for each account that opens or merges one:
  "Keep my email addresses private" and "Block command line pushes that expose my email" are both on. GitHub makes a commit of every pull request by itself,
  `refs/pull/N/merge`, and without the first of the two its author has the account's own address, whatever the commits have. In a public repository anybody can fetch it,
  and only GitHub's support can take it away. The second is no guard of a history: GitHub looks at the newest commit of a push alone, and takes a private address in an older one below it. `push` and
  `addresses` read every commit. A push that GitHub refuses by it (`GH007`) is told with what to do. No command here can see the setting: `gh` would need a login that may read the account (`user`), and none is asked for. `push` and `addresses` say so each time.
  `roads public addresses --remote` reads the authors in `refs/pull/*/head` and `/merge` at origin, and a private one is a find: look once after the first pull request, while the repository is still private.
  `noreply@github.com` is no find there as the committer: GitHub writes it into each commit that it makes, a merge or an edit in the browser, and it is nobody's. As an author it is one, and so it is on our own branches, where
  `roads land` makes every commit: one that GitHub made came in past it.
- `push` looks for leaks itself, for the commit it sends. It sends that commit as `trunk`, no tag and no other branch, to the address that it looked at, and
  only if the remote still has what it had then. No hook runs, and settings of git that lead that address elsewhere, or send more, are a refusal.
- Before the first push to a name that the private repository had: rename that one first. GitHub leads the old name to it until another takes it.
  `push` refuses a remote that holds a branch, a tag or a history that is not known here.
- A branch or a tag whose name is a whole hash, or a tag `trunk`, is refused by every command, and by `roads release` too: git would take it for what it is named after.

## What `leaks` finds

In every file as every commit has it, also what a later commit takes away; in the files' names, the messages, authors and tags: private names,
paths of somebody's machine, addresses, hosts of a private network, other repositories of the same owner, files that stay private, commits of the
private repository, dead links in the last commit's Markdown, and secrets, by [gitleaks](https://github.com/gitleaks/gitleaks), pinned by version and hash.

It reads through escapes (`\/`, `\n`, `\x2f`, `\057`, `\u002f`, `%2f`, `&#47;`, CSS's `\2f `, quoted-printable's `=2F`), tags inside a word, letters that look like others
(`é`, `ẹ`, `ﬆ`, `ⓚ`, a Cyrillic `е`), UTF-16 and UTF-32, base64 and hex, also over several lines or strings, zip, gzip, bzip2, zlib and tar, one inside the other up to four deep.

**What it cannot read is a find**, never silence: every image (nobody here sees what it shows; what else is in its file, such as where a photograph was made, take out
before: `exiftool -all= FILE`), every archive (what stands between its parts is not read), a PDF, PostScript, RTF, a cipher with its usual head, a pointer of Git LFS, any other
binary file, words in another encoding, control characters, a file over 64 MB, what unpacks to more than 128 MB, base64 more than four deep, escapes more than eight deep. A
person looks at it, and accepts that content by its hash.

**It does not see:**

- base32, base85, bytes written as decimal numbers (`107, 101, 115`), a name reversed or in rot13, any cipher without a head;
- a name of the kind `=wren` in its plural, or right behind letters that are no word, as in `"%swren"`;
- a name of the kind `=ab1` where its digits go on, as in `ab12`; `=anakestrel` in two words, which is the line `=ana-kestrel`; the words of a name turned round (`kestrel, ana`);
- base64 of less than eight characters (six with their `=`), hex of less than four bytes: `wrn` alone is `d3Ju`;
- letters of another script than Latin in half width, in a circle or joined to one sign (`ｱ`, `㋐`, `ﻻ`); a letter with marks is found in all scripts, as one character or as several;
- another spelling (`Djordje`), another script, an abbreviation, a typing error, unless each has its line;
- an address in words (`somebody at mail dot example`), a host of a private network by a name that nobody would know for one, or that is written as code is (`Zmaj.Local`);
- when a commit was made, and in which time zone;
- a private matter told without a name.

So somebody reads the tree.

A private name is shown to a person at a terminal. In a pipe, a log or `--json` its list and line stand for it (`names.txt:12`), and a file whose own name
has a find in it is told by its hash. What is found and what is wrong go to two streams, and each is judged by itself. For gitleaks the texts stand for a while in a
directory of this user alone, with a mark in it; it goes when the run ends, and what a killed run left goes with the next one, by that mark.
