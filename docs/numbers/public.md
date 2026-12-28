# What `roads public leaks` finds and costs

2026-12-24, Apple M5 Pro, macOS 27, Go 1.27.5. **Not a quiet machine**: load average 18. All in throwaway clones, with invented names.

**Against qr's `leaks.py`**, which it takes over from. Planted in one tree: every text and file that qr's own test plants, with invented names, and what
that script does not claim to see.

| | planted | `leaks.py` finds | `roads` finds | found by `leaks.py`, missed by `roads` |
|---|---|---|---|---|
| planted files | 110 | 91 | 102 | 0 |
| iskra's tree, fourteen words, most of them common, as names (finds by file, kind and name) | | 903 | all but 1 | 1 |
| qr's tree, the same | | 818 | all but 2 | 2 |

The 1 and the 2 are patterns that `leaks.py` has for qr alone, such as a task's name of a hook that does not ship. A line of `names.txt` does the same.
The 7 planted files that nobody should find are found by neither, but for one that holds a name by accident of the planter (`kest rel`), found by both.

What `roads` adds: a letter with a mark or in full width, a character nobody sees inside a word, `\057`, `%252F`, base64 cut into strings over short lines, base64 in
base64, a list of `0x6b, 0x65`, hosts of a private network, and what is inside zip, gzip, bzip2, zlib and tar, where `leaks.py` refuses the file unread. This table is of the
first version, which still read PNG and JPEG; the second makes every image a find.

**Against 77 ways to hide a name**, planted by an independent reviewer (`TestAttacks`), 2026-12-25:

| | found, by its line | told as not read | nothing said |
|---|---|---|---|
| the first version | 33 | 2 | 42 |
| the second | 63 | 6 | 8, each in the list "It does not see" |

**What that costs**: over the whole histories of iskra and qr (4603 files) with invented names, the wider search for hosts, addresses and paths tells 5 finds more than the
first version, beside 860 images.

**Time and memory**, `roads public leaks` over iskra's whole history, gitleaks with it (177 commits, 1888 files): 6.6, 6.7 and 7.2 s on three cores, 17 s of processor,
73 MB at most as `/usr/bin/time -l` tells it; at load 36 it took 10.5 to 11.8 s. Over one clean commit of it (395 files): 2.6 s. `roads public addresses`: 0.2 s, 9 MB.

The second version, 2026-12-25, on the same clone at load 60: 24.4 and 25.8 s, 20 s of processor, 77 MB; the first version beside it: 15.0 s, 16 s of processor, 71 MB. No quiet
run of it has been made.
