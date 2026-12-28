# What a commit waits for in commit-msg

2026-12-26, Apple M5 Pro, macOS 27, Go 1.27.5 through proto's shim, load average 7 to 8. The same good `feat`, ten rounds of 10 runs each, `moon run :bench`. The bound is 25 ms.

| ms | median | least | most |
|---|---|---|---|
| `built`: the program alone | 9.2 | 8.9 | 9.9 |
| `hook`: this repository's `.githooks/commit-msg`, nothing changed | 23.6 | 22.4 | 24.3 |
| `gorun` | 63.7 | 62.5 | 67.6 |
| `gotool` | 62.5 | 61.4 | 66.7 |

A run just before it, at the same load, had the hook at 24.4 (23.7 to 44.5: one round was disturbed). Until that day it was over the bound, on a machine at load 5 as well (median 26.2). The shell read what the program was built from
with a loop of `read`, which asks the system for one byte at a time: 3 ms for 5 kB. It now reads the file at one go. The old and the new one by turns, 100 runs each, load 7: 27.5 and 24.2 ms.

## Before that

2026-12-24, Apple M5 Pro, macOS 27, Go 1.27.5 through proto's shim. **Not a quiet machine**: load average 16 to 20. To be read as proportions.
A good `feat` with a body and a reference, ten rounds of 10 runs each, all five side by side in every round:

    ROADS_SHELL_HOOK=../iskra/.githooks/commit-msg moon run :bench

| ms | median | least | most |
|---|---|---|---|
| `built`: the program alone | 11.0 | 9.0 | 14.0 |
| `hook`: this repository's `.githooks/commit-msg`, nothing changed | 25.6 | 21.7 | 66.8 |
| `shell`: iskra's hook, in shell | 31.9 | 25.6 | 42.7 |
| `gorun`: `go run . commit`, what this hook did before | 71.8 | 64.5 | 95.4 |
| `gotool`: `go tool -modfile=… roads commit`, inside roads itself | 73.3 | 65.7 | 86.6 |

A run ten minutes before, at load 13 to 18, had the hook at 24.5 (22.8 to 29.1) and the shell at 28.9.

`gotool` is not what another repository pays: there `go tool` also reads that repository's module of tools. That is not measured.

The hook starts a shell, asks where the toolchain is and hashes the sources (`.githooks/roads`), and only then runs the program. After a change of a source,
`go.mod`, `go.sum`, `.prototools` or the toolchain it builds first: some 0.2 s with Go's cache warm, a second or more without.

The program, darwin/arm64, `-trimpath`: 4.0 MB, stripped 2.7 MB; an empty Go program is 1.35 MB stripped (measured at the first build of it).

With `release` in it (R2, the same day, load 22) the program is 5.9 MB, and 30 good messages one after another take 0.30, 0.31 and 0.33 s, against 0.29, 0.29 and
0.29 s before it: some 0.7 ms more a commit. After its review it is 6.1 MB, with its own sources in it; the time was not measured again.

## Raw

2026-12-26:

    1:57  up  9:48, 1 user, load averages: 6.92 10.17 15.59
    BenchmarkHook/built-18         	      10	   9246708 ns/op
    BenchmarkHook/hook-18          	      10	  23703546 ns/op
    BenchmarkHook/gorun-18         	      10	  63275421 ns/op
    BenchmarkHook/gotool-18        	      10	  61680962 ns/op
    BenchmarkHook/built-18         	      10	   8945075 ns/op
    BenchmarkHook/hook-18          	      10	  24003421 ns/op
    BenchmarkHook/gorun-18         	      10	  63727758 ns/op
    BenchmarkHook/gotool-18        	      10	  61429896 ns/op
    BenchmarkHook/built-18         	      10	   9279038 ns/op
    BenchmarkHook/hook-18          	      10	  23583179 ns/op
    BenchmarkHook/gorun-18         	      10	  63662692 ns/op
    BenchmarkHook/gotool-18        	      10	  61410171 ns/op
    BenchmarkHook/built-18         	      10	   8917092 ns/op
    BenchmarkHook/hook-18          	      10	  23338008 ns/op
    BenchmarkHook/gorun-18         	      10	  62881654 ns/op
    BenchmarkHook/gotool-18        	      10	  62854046 ns/op
    BenchmarkHook/built-18         	      10	   9061108 ns/op
    BenchmarkHook/hook-18          	      10	  22429567 ns/op
    BenchmarkHook/gorun-18         	      10	  67633983 ns/op
    BenchmarkHook/gotool-18        	      10	  64977875 ns/op
    BenchmarkHook/built-18         	      10	   9934183 ns/op
    BenchmarkHook/hook-18          	      10	  23763367 ns/op
    BenchmarkHook/gorun-18         	      10	  64863225 ns/op
    BenchmarkHook/gotool-18        	      10	  62174571 ns/op
    BenchmarkHook/built-18         	      10	   9406596 ns/op
    BenchmarkHook/hook-18          	      10	  24273504 ns/op
    BenchmarkHook/gorun-18         	      10	  62855671 ns/op
    BenchmarkHook/gotool-18        	      10	  64034600 ns/op
    BenchmarkHook/built-18         	      10	   8965417 ns/op
    BenchmarkHook/hook-18          	      10	  24262267 ns/op
    BenchmarkHook/gorun-18         	      10	  62538996 ns/op
    BenchmarkHook/gotool-18        	      10	  62834771 ns/op
    BenchmarkHook/built-18         	      10	   9119850 ns/op
    BenchmarkHook/hook-18          	      10	  22611979 ns/op
    BenchmarkHook/gorun-18         	      10	  64388400 ns/op
    BenchmarkHook/gotool-18        	      10	  61890558 ns/op
    BenchmarkHook/built-18         	      10	   9342129 ns/op
    BenchmarkHook/hook-18          	      10	  22743467 ns/op
    BenchmarkHook/gorun-18         	      10	  64917546 ns/op
    BenchmarkHook/gotool-18        	      10	  66661338 ns/op
    1:57  up  9:49, 1 user, load averages: 7.82 10.16 15.46
Tasks: 1 completed
 Time: 20s 124ms

2026-12-24:

    19:27  up 27 days, 17:58, 1 user, load averages: 20.32 19.39 18.88
    BenchmarkHook/built-18         	      10	  14035521 ns/op
    BenchmarkHook/hook-18          	      10	  66796558 ns/op
    BenchmarkHook/gorun-18         	      10	  95374858 ns/op
    BenchmarkHook/gotool-18        	      10	  85287208 ns/op
    BenchmarkHook/shell-18         	      10	  32264204 ns/op
    BenchmarkHook/built-18         	      10	  11064600 ns/op
    BenchmarkHook/hook-18          	      10	  26547754 ns/op
    BenchmarkHook/gorun-18         	      10	  80662517 ns/op
    BenchmarkHook/gotool-18        	      10	  86613188 ns/op
    BenchmarkHook/shell-18         	      10	  38390229 ns/op
    BenchmarkHook/built-18         	      10	  13182646 ns/op
    BenchmarkHook/hook-18          	      10	  30684283 ns/op
    BenchmarkHook/gorun-18         	      10	  81744175 ns/op
    BenchmarkHook/gotool-18        	      10	  86021079 ns/op
    BenchmarkHook/shell-18         	      10	  42714538 ns/op
    BenchmarkHook/built-18         	      10	  11580304 ns/op
    BenchmarkHook/hook-18          	      10	  24992271 ns/op
    BenchmarkHook/gorun-18         	      10	  69717146 ns/op
    BenchmarkHook/gotool-18        	      10	  66244717 ns/op
    BenchmarkHook/shell-18         	      10	  25614850 ns/op
    BenchmarkHook/built-18         	      10	   9012200 ns/op
    BenchmarkHook/hook-18          	      10	  21844908 ns/op
    BenchmarkHook/gorun-18         	      10	  65198979 ns/op
    BenchmarkHook/gotool-18        	      10	  65724921 ns/op
    BenchmarkHook/shell-18         	      10	  26002012 ns/op
    BenchmarkHook/built-18         	      10	   9591429 ns/op
    BenchmarkHook/hook-18          	      10	  21663633 ns/op
    BenchmarkHook/gorun-18         	      10	  66951367 ns/op
    BenchmarkHook/gotool-18        	      10	  72542596 ns/op
    BenchmarkHook/shell-18         	      10	  25903112 ns/op
    BenchmarkHook/built-18         	      10	   9514962 ns/op
    BenchmarkHook/hook-18          	      10	  21754933 ns/op
    BenchmarkHook/gorun-18         	      10	  64488042 ns/op
    BenchmarkHook/gotool-18        	      10	  68199862 ns/op
    BenchmarkHook/shell-18         	      10	  32881350 ns/op
    BenchmarkHook/built-18         	      10	  10916562 ns/op
    BenchmarkHook/hook-18          	      10	  26172425 ns/op
    BenchmarkHook/gorun-18         	      10	  77012479 ns/op
    BenchmarkHook/gotool-18        	      10	  73961362 ns/op
    BenchmarkHook/shell-18         	      10	  31623071 ns/op
    BenchmarkHook/built-18         	      10	  10950338 ns/op
    BenchmarkHook/hook-18          	      10	  26611008 ns/op
    BenchmarkHook/gorun-18         	      10	  73796112 ns/op
    BenchmarkHook/gotool-18        	      10	  76992046 ns/op
    BenchmarkHook/shell-18         	      10	  32947329 ns/op
    BenchmarkHook/built-18         	      10	  12090471 ns/op
    BenchmarkHook/hook-18          	      10	  22109233 ns/op
    BenchmarkHook/gorun-18         	      10	  67358146 ns/op
    BenchmarkHook/gotool-18        	      10	  69212483 ns/op
    BenchmarkHook/shell-18         	      10	  27343612 ns/op
    19:28  up 27 days, 17:58, 1 user, load averages: 16.05 18.41 18.54

The first measurement, the same day at load 33 to 40, five samples of 40 runs, one kind after the other (ns/op). `gotool` was told as "another
repository's" then, which was wrong.

    built   7785024 7771446 7489418 8233204 7768521
    shell   60896322 56387553 55121932 57091742 54036074
    gorun   108813407 104743659 106226682 102748760 105544683
    gotool  106951660 102714997 108839354 103880911 105450954
