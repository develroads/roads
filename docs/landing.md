# Landing a branch

`trunk` has one commit for each change ([why](design.md#landing)), and holds only what was checked **as that very commit**.

    roads land feat/ui/0005-flex-grid                            makes the commit, runs the gates, and stops
    ROADS_MERGE_APPROVED=1 roads land feat/ui/0005-flex-grid     the same, and lands it: what has passed is not run again

Without a name it is the branch that is checked out. **The variable is no approval.** It stops accidents. Without it nothing leaves this machine and `trunk` stays.

| | What happens | If it stops here |
|---|---|---|
| 1 | origin's `trunk` is fetched. The branch's worktree has to hold nothing uncommitted, and `trunk`'s checkout nothing that would be written over | nothing was made |
| 2 | the commit is made on top of `trunk`, by git alone: no checkout is touched. A branch that is behind is brought up to date by that; a conflict is told, with the files | |
| 3 | the message is held to our grammar, and the commit to its changeset | |
| 4 | the gates that `land` in `roads.json` names run on the commit, in a clone made for it | what passed is remembered |
| 5 | all is asked again; the commit goes to origin's `land/<branch>` | the next run goes on with the same commit |
| 6 | GitHub has to be green on that commit: `.github/workflows/check.yml` has succeeded with each of its jobs, every other workflow is done, and no check and no status is red. A red one is told with its job and the link | the same |
| 7 | all is asked again; origin's `trunk` moves to that commit, if it still is what the commit was made on, and `land/<branch>` goes, in one push | the next run finds that it has landed |
| 8 | `trunk` here follows, with its checkout | it has landed at origin, and that is said (`there` in `--json`): the next run goes on here |
| 9 | the branch and its worktree go, if they hold nothing that has not landed | the same: `roads land` of that branch takes them away |

Where there is no origin, 5 to 7 fall away, and `roads` says so. With an origin on GitHub **where `check.yml` does not run, nothing lands**, whatever else is green: what was not looked at does not pass.

`trunk` gets the very commit that GitHub has looked at as `land/<branch>`, and so the workflow does not run again there: its proof is of the commit, and not of a branch.

**What waiting does not mend ends it at once**, with the next step: nobody logged in with `gh`, no `gh`, a name that GitHub does not know, no `check.yml` in the commit, or one that does not begin within two minutes, or is skipped. A cancelled one is run again: it says nothing of the code. What may pass
(no network, GitHub's own trouble, too many questions) is said when it is first seen, and asked again until `--limit`. A `gh` that nobody is logged in with says "not found" of everything: `roads` asks who asks before it believes that.

**A pull request stays open** when its branch lands here, since what landed is another commit: the landing says which, and the `gh pr close` that closes it.

## The message

One commit gives its own. Several give a draft: their subjects, their reasons, the footers of all. It is printed and kept, and it is for a person to
finish: `roads land <branch> --message <file>`. A draft that is there already and differs is not written over.

Whoever writes the message, no footer of the branch may get lost, nor what a contributor's commits credit. `Refs: #7` beside `Fixes: #7` is one. A contributor is who
is neither the one that lands nor in `docs/release-signers`: the commit has the first contributor as its author, whoever mended it since, and each other one
as `Co-authored-by:`. Our own commits credit nobody.

## The gates

Passed is remembered for the tree, the tree of `trunk` below it, the toolchain and this `roads`: a gate may ask what differs from `trunk`. What
`roads release check` has passed for a tree counts too. Whatever is not run again is told. A tool that a gate takes from `PATH` is **not** part of that: after a new linter, take away
`.git/roads/release`, or pin it in `tools/go.mod`, where the tree knows it.

The gates are the branch's own. Where it changes what they are made of, each such file is named: `roads.json`, `moon.yml`, `.moon/`, `.prototools`, `.githooks/`, `.github/workflows/`, and the scripts, lists and
programs that these name. That is a note and no refusal: read it before the green. It is found by words; a file whose name a script makes up is not found.

A gate that asks for `origin` fails: the clone has none on purpose, and the refusal says so. It has `trunk`. What needs origin itself is for a workflow on GitHub.

**The clone is no wall.** It has no remote, and nothing in it names the repository, so that a gate that pushes, deletes a branch or writes beside git's files does it to the clone. But a gate runs as you, with your
home and your keys: who wants to can find the repository, write a pass, or anything else. A branch of somebody you do not trust is read before its gates run, or run where nothing is yours.

A gate has passed only if it ended by itself, with exit code 0, left nothing running that holds its output, changed nothing in the clone, and did not say that the disk is
full. `--limit` (2 hours) is for all gates together, and once more for GitHub; a gate that goes over it is stopped, with all that it started. While they run a line every half a minute says for how long.
What they print is also in a file, and its name is in the first line: `tail -f` it from another shell.

## What moves meanwhile

`trunk`, the branch, a file in its worktree, another run's commit: each is asked again before anything leaves and before `trunk` moves, and is a refusal. Run it
again: the commit is made anew, on what is there now. A branch or a tag whose name is a whole hash, or a tag `trunk`, is refused as well:
git would take it for what it is named after. Two landings at once run their gates side by side. `trunk`'s checkout is
looked at and moved by one at a time: the other waits, says for which process and branch, and is then told that `trunk` has moved. The turn is a lock on `.git/roads/turn`, which
`roads` gives back when it is done, whatever a hook of yours has left running. Where `roads` was killed, the system gives it back once the git that it ran, and all that this one's hooks started, have ended. On Windows a git that outlives a killed `roads` holds no turn; that is not tested.

## What was taken back

A commit that was reverted is in `trunk`'s history for ever, and what it brought is not on `trunk`. So a branch that has landed counts as landed only while doing its commit once
more would change nothing. Where it would, or where the same lines have changed since and nobody can tell, `roads` refuses, deletes nothing, and tells the `git rebase --onto` that lands it again
and the command that gives it up. It is the same for a branch built on one that has landed.

## What was killed

Run it again: it goes on where it was. If git was killed while it wrote in `trunk`'s checkout, its `index.lock` is still there. An editor's git may hold one as well, so `roads` never takes it away: it
says which file it is. Without it the next run knows the files that are to the byte what lands, and goes on; one that is anything else, half a file too, is named and stays as it is.

## Conflicts

A branch is brought up to date without this machine's settings: **a merge driver has no say**, as one may keep one side and lose the other in silence. What `trunk`'s `.gitattributes` says of git's
own ways (`union`, `binary`) holds. A conflict is mended by `git rebase` on the branch, where the driver works and is seen. A partial clone that lacks a file for this is told by git; fetch it first. So is a shallow one that is cut off above the
place where the branch left `trunk`: `git fetch --unshallow`.

## A branch built on another

Once the lower one has landed, the upper one lands without what that one brought: `.git/roads/landed` has what each branch landed as. To go on working on the upper
one, run the `git rebase --onto` that is told when the lower one lands. `roads` moves nobody's branch.

## What stays

The branch stays, with a word why, where it has moved since; where git is in the middle of a rebase, a bisect, a merge, a cherry-pick or a revert with it, in any worktree; where its worktree is locked, or is
the main one, or is where you stand, or is not there because a disk may be away, or has submodules, which git does not take away; or where something lies in it that no commit has. Files that git ignores count, but for `.bin/`, `.moon/cache/`, `.moon/docker/`, `node_modules/` and `.DS_Store`. A copy of the branch at origin stays: the command that takes it away is told. A branch that is given up after GitHub has seen it leaves
its `land/<branch>` there: `git push origin --delete land/<branch>`.

A submodule lands as the commit that is noted of it. That commit has to be on a branch of the submodule's own remote, or below a tag, as the worktree last saw it: one that is in the worktree alone is refused, since nobody could fetch it.
Where the submodule is not checked out there, or is shallow, that cannot be told, and a note says so. Its checkout beside `trunk` is not touched: `git submodule update` is yours, and until then the next landing that changes it finds it in the way.
