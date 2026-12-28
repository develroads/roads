# Security

Report a vulnerability privately, through [GitHub's form](https://github.com/develroads/roads/security/advisories/new), never in an issue. A first answer comes within 14 days. We ask for up to
90 days of silence while a fix is made; then the fix, the advisory and your name, if you want it there, are published together.

The newest version is supported, and no older one. A fix is a new version, with a line under *Security* in the changelog.

<!-- roads writes what is above. What is this repository's own goes below, and roads leaves it alone. -->

roads reads what others wrote: messages, branches' names, settings, changesets, papers, and the answers of GitHub and of Go's proxy. And it signs, pushes and writes files.
What counts as a vulnerability:

- a version, a commit or a page that goes out without what [releasing](docs/releasing.md) and [landing](docs/landing.md) ask for;
- a private name, path, address or secret that `roads public` passes though [going public](docs/going-public.md) does not say it may, or that roads itself tells to a proxy, a log or a screen;
- outside text that runs as a command, writes outside the repository, or reaches the terminal with its control bytes;
- a panic on any input, or unbounded time or memory.

The variables `ROADS_MERGE_APPROVED` and `ROADS_RELEASE_APPROVED` stop accidents. They are no approval, and who gets past them has found nothing.
