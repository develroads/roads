---
kind: added
---

`roads land` and `roads release tag` want `.github/workflows/check.yml` to have succeeded on that very commit, with every job: another workflow's green, or a skipped one, does not pass. A cancelled one is told to be run again.
