# Caliper

Caliper is the architecture analyzer of the Orchard suite. It maps how a
repository's code depends on itself, checks the repository against its own
structure rules, and shows what changed. A caliper is the tool that
measures a part without changing it.

It is one command line program, for people and for the agents that write
the code. It runs on a checkout. It is not a service, and it has no
sign-in.

## What it does today

The program, its check, its release, the map its commands will read, and
the first reader that fills it are here. No command reads the map yet.

| Command | What it does |
| --- | --- |
| `caliper help` | Lists the commands |
| `caliper version` | Prints the version |

The map holds a repository's parts at four sizes (the repository, its
units, files, and symbols), the links between them, and what was measured,
found, tested, and owned on each. Each fact has a name that lasts: it holds
no line number, and it follows a file that git says was renamed. So the
facts of two commits compare one by one.

The history reader fills the map from git alone, so it works for any
language. Each commit is one change: who made it, when, the files it
touched, and the ones it renamed. The files that change together are the
ones a change names. A file is followed through renames on every branch.
A merge counts only for a file it made or renamed itself, since the commits
it merged hold the rest. A file that is no longer there is not named. Two addresses of one person are one author
when the repository's `.mailmap` says so.

What git can answer again is cached in the clone's git directory, under
`caliper/cache`. Deleting it changes no answer.

`orrery.yaml` lists the domains the product is made of, and each feature
from the release that ships it.

## What it holds to

- It ships no rule and gives no score. A repository's rules are its own.
- Nothing requires it.
- It writes no reader for Python. A Python repository still gets what the
  readers for every language give.

## Build it

It needs Go, at the version `go.mod` names.

```sh
make build    # dist/caliper
make check    # the whole check: format, vet, and tests
```

## Releases

Each release carries the program for macOS, Linux, and Windows, on amd64
and arm64, with a `SHA256SUMS`. The same files are one signed artifact,
`ghcr.io/orchard-suite/caliper:cli-<version>`.

## License

MIT. See `LICENSE`.
