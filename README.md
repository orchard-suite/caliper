# Caliper

Caliper is the architecture analyzer of the Orchard suite. It maps how a
repository's code depends on itself, checks the repository against its own
structure rules, and shows what changed. A caliper is the tool that
measures a part without changing it.

It is one command line program, for people and for the agents that write
the code. It runs on a checkout. It is not a service, and it has no
sign-in.

## What it does today

| Command | What it does |
| --- | --- |
| `caliper hot` | Ranks a repository's modules by heat, hottest first |
| `caliper shape` | Says how many modules a typical change touches |
| `caliper ties` | Lists the pairs of files that often change together with no link between them |
| `caliper help` | Lists the commands |
| `caliper version` | Prints the version |

`caliper hot` works on any git repository, in any language. Heat is how
many commits touched a module times how many lines it holds now, so what is
big and changes often comes first. A module is the package a reader named.
Where no reader knows the language, it is a directory and the files right in
it. So it is in TypeScript too, where one package may be the whole system.
Every commit counts, and counts once for each module it touched.

`caliper shape` answers one number, the change spread: how many modules a
typical change touches. When it is high, or it grows, the lines between the
modules sit in the wrong place. It is the geometric mean over the newest 200
changes, so one commit that touched everything hardly moves it, and no commit
is left out as too big.

`caliper ties` counts the pairs of files that often change together, and
lists the ones no link in the code explains, most often first.
`caliper ties <file>` lists what changes with one file, named by its path
from the repository's root. Two files often change together when at least 5
commits touched both, and those are at least half of the commits that
touched either. A commit of more than 50 files pairs nothing, and neither
does a rename. A pair is left out when a link joins the two files or the
packages they are in, or when they are in one package. In TypeScript, where
a package may be the whole system and each file names the files it uses, only
a link between the two explains them. Links come from the readers of each
language. Until one reads yours, every pair is listed, and the answer says
so. The count means the same at every commit, so `--at` compares a
repository with its own past.

A command that reads the map takes `--at <commit>`, any commit in place of
the checkout's own, and `--repo <directory>`, a repository in place of the
one you are in. It reads what is committed, never an edit that is not. An
answer is at most 4,000 bytes. When more is left, its last line is the call
that reads on, of the same commit.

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

The size reader counts the lines of each text file, in any language.

The Go reader names every package of every module in the repository, the
files in each, what each file imports, and which files are tests. A third-party
package is a part too, and so is one of the standard library, under a
toolchain of its own. It gives what `go list` knows, for every system and
every build tag at once. It reads the committed files itself, so it needs no
Go on the machine, fetches nothing, and checks no types. A program kept
beside a package behind `//go:build ignore` is not part of that package.

The Terraform reader names every root and every module, and the links their
code declares: the modules a file calls, the providers it requires, and the
roots whose state it reads. It parses with the library Terraform itself
uses. It holds no sign-in and runs no plan, so a link only a plan can work
out, such as a lookup by name, is not there.

- A root is a folder that says where its state is kept, or that an
  `infra.yaml` applies. It goes by its name in the Orrery catalog: the
  service its `infra.yaml` names, such as `github/acme/infra/network`, or
  else the repository's forge and path with the folder, read from the
  clone's `origin`. A clone from no known forge names it by its folder.
- A module of the repository is its folder, such as `./modules/tags`. Any
  other is its address, however the code reaches it, with no version.
- A state the code reads and no root here keeps is a part of its own. One
  whose place the code works out from a variable is left to a plan.
- Terraform that does not parse is a finding on its file, and the rest is
  still read.

A company that keeps a list of its roots, in the order it runs them, names
the file in `CALIPER_ROOTS`, and each root on the map gets its place in that
order. It is the list the infra tool reads, in YAML or JSON, alone or inside
a larger file. Caliper keeps no list of its own.

```yaml
- root: github/acme/infra/network
- root: github/acme/infra/apps/shop
```

The TypeScript reader names every package of a TypeScript or JavaScript
repository, the files in each, which files are tests, and what each file
imports: by `import`, `export from`, `import()`, `require()`, a type, or a
reference path. An import leads to the file it means, through workspaces, the
paths of a `tsconfig.json`, and a package's `exports`. It leads to the
package where the file is a built one the commit does not hold. A third-party package is a part
too, and so is a module Node or Bun brings, under a toolchain of its own. A
package goes by its name, and by its directory when it sits inside another
package that does not join it to its workspace. An import of a file the
commit does not hold, such as a generated one, is left out. The reader works
on the committed text alone: it needs no Node, installs nothing, and checks
no types.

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
