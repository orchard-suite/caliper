# Caliper

Caliper is the architecture analyzer of the Orchard suite. It maps how a
repository's code depends on itself, checks the repository against its own
structure rules, and shows what changed. A caliper is the tool that
measures a part without changing it.

It is one command line program, for people and for the agents that write
the code. It runs on a checkout. It is not a service, and it has no
sign-in.

## Install it

Install the plugin, and that is all of it. It holds the program for macOS,
Linux, and Windows, on amd64 and arm64, and a small launcher that starts the
one that fits. An agent gets the tools at once, and `caliper` is on the path
of the commands it runs. There is no program to copy and nothing to sign in
to.

A company serves the plugin from its own marketplace, and its shed file
admits it by the release's signature. See [Releases](#releases). To take it
straight from this repository, a marketplace names the release's zip:

```json
{
  "name": "caliper",
  "source": {
    "source": "archive",
    "url": "https://github.com/orchard-suite/caliper/releases/download/v<version>/caliper-plugin-<version>.zip",
    "sha256": "<the zip's sha256, which the release shows beside it>"
  }
}
```

This repository's own files are no plugin to install: they hold no program.

## What it does today

| Command | What it does |
| --- | --- |
| `caliper hot` | Ranks a repository's modules by heat, hottest first |
| `caliper shape` | Shows a repository's layout, or every fact that changed since a commit |
| `caliper ties` | Says what a part ties together, and what a change to it can reach |
| `caliper check` | Says what a change breaks, or what an import would before anyone writes it |
| `caliper gate` | Stops a change that breaks a law anew or grew past its plan, before it lands |
| `caliper plan` | Prints a plan of the parts a change will touch, for someone to agree to |
| `caliper laws` | Shows a repository's own structure laws, and what breaks each |
| `caliper checkers` | Names the free linters and scanners that fit a repository, and how to add them |
| `caliper hook` | Answers an agent's runtime after each edit; the plugin starts it |
| `caliper keep` | Prints what git cannot give again about HEAD, for a landing to keep |
| `caliper push` | Sends HEAD's numbers and laws to an Orrery catalog, after a landing |
| `caliper review` | Shows what the AI reviewer found, what is unsure, and which parts it read |
| `caliper rule` | Proves that a scanner rule finds a security flaw that was fixed, and passes its fix |
| `caliper grade` | Scores a code scanner, an AI reviewer, and both on flaws whose answers are known |
| `caliper mcp` | Serves the agent tools, on standard input and output |
| `caliper help` | Lists the commands |
| `caliper version` | Prints the version |

`caliper hot` works on any git repository, in any language. Heat is how
many commits touched a module times how many lines it holds now, so what is
big and changes often comes first. A module is the package a reader named.
Where no reader knows the language, it is a directory and the files right in
it. So it is in TypeScript too, where one package may be the whole system.
Every commit counts, and counts once for each module it touched.

`caliper shape` shows what a repository looks like: its units from the top
layer down, how many units use each and how many it uses, and any cycle. A
unit is a package a reader named, or a directory where none did. A part sits
one layer above the highest part it uses. Only a link inside a cycle ever
points up, and the layers are ordered so that the fewest links do. Those
links are the cheapest cut that ends the cycle, and the answer lists them.
For a cycle of up to 16 parts no cut is cheaper. A bigger one gets a good
cut, and the answer says it is not proven. A test may use what uses the part
it tests, so links from test files are left out. `--level` picks the size of
part: `repository` for the totals alone, `unit`, or `file`.

`caliper shape --since <commit>` compares that commit with the one read, and
names what is new, gone, changed, or moved: cycles, units, and which unit
uses which. `--level file` names every fact on the map. A renamed file is
moved, and keeps its facts.

It also says the change spread: how many modules a typical change touches.
When it is high, or it grows, the lines between the modules sit in the wrong
place. It is the geometric mean over the newest 200 changes, so one commit
that touched everything hardly moves it, and no commit is left out as too
big.

`caliper ties <part>` is the question to ask before a change. A part is a
file or a directory, named by its path from the repository's root, or a
package, named as its language names it. The answer has five sections:

- `used-by`: the parts that use it, with how many of their files do, and
  how many of those are tests. A link no file makes, such as one a plan
  resolved, counts none.
- `uses`: the parts it uses, the repository's own first.
- `changes`: the files outside it that often change with it, the ones no
  link explains first.
- `laws`: the repository's own laws that bind it. A law limits `its uses`,
  `its users`, or `both`. The laws that name it come first, and then the
  ones that keep all other code from something. A repository with no laws has
  no such section.
- `reach`: every part a change to it can reach, by how many links away it
  is, with the test files behind each. A test passes nothing on, so a
  package that only tests with the part does not pull in what uses that
  package.

Each section gets a share of the answer. `--show <section>` gives one all of
it. Where a language's links lead to whole packages, as Go's do, one file is
answered for by its package, and the answer says so. It says what a change
can reach, never what it will: a link is followed whatever the change was.
Where no reader knows the code, only `changes` is answered.

`caliper ties` with no part lists the pairs of files in the whole repository
that often change together with no link between them, most often first. Two
files often change together when at least 5 commits touched both, and those
are at least half of the commits that touched either. A commit of more than
50 files pairs nothing, and neither does a rename. A pair is left out when a
link joins the two files or the packages they are in, or when they are in
one package. Links come from the readers of each language. Until one reads
yours, every pair is listed, and the answer says so. The count means the
same at every commit, so `--at` compares a repository with its own past.

`caliper check` says which laws a change breaks. It names each new break, with
the law's fix, and each cycle the change made or grew.

```sh
caliper check                  # your edits, or the last commit when there are none
caliper check --since main     # everything since a commit
caliper check --at 1a2b3c4     # one commit
```

- A break that was there before the change is counted and not listed;
  `caliper laws` lists it. A renamed file keeps its breaks. One that moves to
  where a law forbids what it uses breaks that law anew.
- The change is judged by the laws as they now stand. When it edits them, the
  answer says so.
- A law that [holds what a checker finds](#hold-what-a-checker-finds) is judged
  only when `CALIPER_FINDINGS` names what it found in this tree. Without it,
  the answer says the gate judges that law.
- It gates nothing: a broken law is an answer, and exits 0.

`caliper check <part> --uses <name>` tries an import on paper, before anyone
writes it. It names each law the import would break, with the law's fix, and
each cycle it would make or grow.

```sh
caliper check web/cart.go --uses github.com/lib/pq
caliper check web/cart.go --uses ./internal/service --instead-of ./internal/store
```

- The part is a file, a package, or a directory. A package or a directory
  stands for each of its files. A file nobody has written yet goes where its
  path would put it.
- `--uses` takes a name as the code would import it, or a part of the
  repository. The answer's first line says what the name led to.
- `--instead-of` moves an import: the part stops using one thing and uses
  another. The answer then says which breaks and cycles would end, too.
- It writes nothing and gates nothing: a law it would break is an answer.

The plugin asks the same of each edit an agent makes, through a hook that runs
`caliper hook` after every edit and shell command. When the edits not
committed yet break a law, the agent reads the law's fix line beside the
edit's own result, before it goes on.

- Each break is told once to each agent. One that was mended and made again is
  told again.
- The fix line names who rules when the task cannot be done within the law,
  and tells the agent to leave the law alone, stop, and ask them.
- It says nothing when nothing is broken, or when the repository has no laws.
  It never stops an edit.
- A shell command is checked in the repository it was started in. One that
  edits and commits at once leaves no edit to check.
- It has one second. It parses only the files that changed since the last
  tree it read: an edit in 550,000 lines of TypeScript takes about half a
  second on a laptop with little else to do.

`caliper laws` shows the laws a repository wrote for itself, and how its code
stands against each, with the first breaks of every law. `caliper laws <law>`
lists all of one. See [Write a law](#write-a-law). It gates nothing: a
broken law is an answer, and only a law file it refuses is a failure.

`caliper mcp` is what an agent's runtime starts to get the tools
`caliper_ties`, `caliper_check`, `caliper_shape`, and `caliper_hot`. Each one is the command of its name, with
the same arguments and the same answer. A server is started in one checkout;
an agent in another passes its path as `repo`.

A command that reads the map reads the working tree as a commit would take
it: every edit, and each new file git does not ignore. It touches neither
the tree nor the index. An edit is no change until it is committed, so
history is counted up to HEAD. `--at <commit>` reads any commit in its
place, and `--repo <directory>` a repository in place of the one you are in.
An answer is at most 4,000 bytes. When more is left, its last line is the call
that reads on, of the same commit, or of the edits as they then are.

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
code declares: the modules a file calls, the providers it uses, and the
roots whose state it reads. It parses with the library Terraform itself
uses. It holds no sign-in and runs no plan. A link only a plan can work out,
such as a lookup by name, is the plans reader's.

- A root is a folder that says where its state is kept, or that an
  `infra.yaml` applies. It goes by its name in the Orrery catalog: the
  service its `infra.yaml` names, such as `github/acme/infra/network`, or
  else the repository's forge and path with the folder, read from the
  clone's `origin`. A clone from no known forge names it by its folder.
- A module of the repository is its folder, such as `./modules/tags`. Any
  other is its address, however the code reaches it, with no version.
- A state the code reads and no root here keeps is a part of its own. One
  whose place the code works out from a variable is left to a plan.
- A provider the code uses and never requires is one of HashiCorp's, as it is
  to Terraform.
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

The plans reader adds the links between roots that a plan resolved, each
marked `resolved by plans`, beside the `declared` ones the code gives. It
reads the links record
the infra tool writes beside each apply, and runs no plan and holds no
sign-in. Bring the records of every root to a folder, and name it in
`CALIPER_PLANS`:

```sh
az storage blob download-batch --auth-mode login --account-name acmestate \
  --source prod --pattern '*links.json' --destination /tmp/plans/prod
CALIPER_PLANS=/tmp/plans caliper ties apps/shop
```

- It reads every file in the folder, at any depth, whose name ends in
  `links.json`. With all of them at once it finds links one apply could not
  see, by matching what each root reads with what the others make.
- A link is on the map when this repository holds a root at either end. The
  other end may be a root of another repository.
- The records say how things are now, so they are read for the working tree
  and for HEAD. Any other commit has the links kept with its landing.
- A record that does not read stops the command, since the links it held
  would look gone.

The findings reader keeps what the repository's own linters and scanners
found, in any language. Have each checker write SARIF 2.1.0, the standard
findings file, and name the file, or a folder of them, in `CALIPER_FINDINGS`.
A path that is not whole starts at the top of the working tree. Keep that
folder out of git.

```sh
golangci-lint run --output.sarif.path=out/go.sarif ./...
gitleaks dir . --report-format sarif --report-path out/secrets.sarif
CALIPER_FINDINGS=out caliper shape --since main --level file
```

- Each finding sits on its file, with its checker, its rule, and how many
  times the rule was met there. Its name holds no line, so it stays the same
  finding when lines shift or the file is renamed.
- It keeps none of the checker's own words, so a secret a scanner quotes goes
  nowhere.
- A finding in no file the commit holds, such as one a build made, sits on
  the repository. `caliper keep` says how many do. Run a checker from the top
  of the repository, or its paths may lead to no file.
- What the checker says passed, or was told to keep quiet about in the code,
  is no finding. What two runs of one checker both found counts once.
- The map says which checkers ran, so one that found nothing is told from one
  that never ran.
- The findings are of the working tree with its edits, or of HEAD when nothing
  is edited. Any other commit has the findings kept with its landing.
- It runs no checker. A file that does not read, or a checker that says its own
  run failed, stops the command, since old findings would look mended. Only
  `caliper shape --since`, `caliper checkers`, `caliper keep`, and `caliper push`
  read findings, and `caliper gate`, `caliper laws`, and `caliper check` where a law
  [holds what a checker finds](#hold-what-a-checker-finds).

On a [first run](#first-run), Caliper names free checkers to start with.

Git cannot give those links and findings again, so a landing keeps them.
`caliper keep` prints the text of a git note for HEAD: the links in
`CALIPER_PLANS` and the findings in `CALIPER_FINDINGS`, bound to HEAD's tree.
When only one is named, the other stays as it was last kept. It keeps what the
[AI reviewer](#review-for-security-flaws) found and read too, where one ran in
this clone. It prints nothing when the last note still says the same, or when
there is nothing to keep. It
signs and pushes nothing, since whoever lands
holds the key. With release-damnit that is one line of
`release-please-config.json`, and the note is signed and pushed in one act
with the commit:

```json
{ "landing-notes": { "refs/notes/caliper": "caliper keep" } }
```

A read with no records or no findings takes them from the last note at or
before the commit. A plain clone does not fetch notes, so fetch them once, or have each
fetch bring them:

```sh
git fetch origin refs/notes/caliper:refs/notes/caliper
git config --add remote.origin.fetch '+refs/notes/caliper:refs/notes/caliper'
```

A note is held to the commit it is on. Only the [gate](#gate-a-change) asks
who signed it.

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

## First run

A repository with no linter or scanner has no findings to read. Until one has
reported, `caliper shape` and `caliper hot` open with one line that names the
free checkers that fit. `caliper checkers` then says how to add each: what it
looks for, the command that writes its SARIF file, what it needs first, and its
license. An agent can read that and add them to the repository's own check.
A law can then [hold what they find](#hold-what-a-checker-finds).

- What fits is told from the names of the files: their languages, and files
  such as a lockfile. Files under `node_modules`, `vendor`, and `testdata` do
  not count.
- The line goes once a checker has reported and a landing kept it, or when
  `CALIPER_FINDINGS` is set. An answer about a commit named with `--at` has no
  such line.
- Caliper installs and runs none of them, and ships no rule. Each one reports
  what the repository's own settings for it say.

## Write a law

A structure law says which part of the code may use which. One more kind of
law [holds what a checker finds](#hold-what-a-checker-finds). A repository
keeps its laws in `laws/caliper.yaml`, in a folder only its owners change. A
law is data: the parts it names, what it means, where it comes from, and how
to fix a break.

```yaml
owner: the platform team

parts:
  screens: ./web/...
  service: ./internal/service
  store: ./internal/store
  driver: github.com/lib/pq

laws:
  - name: one-store
    says: Only the store may use the database driver.
    from: { decision: "ADR-12, one store" }
    part: driver
    used-only-by: store
    fix: Call the store, and add a method to it when none fits.

  - name: top-down
    says: Screens call the service, the service calls the store, and nothing calls back up.
    from: { escape: "incident 41, a lock held by a screen" }
    layers: [screens, service, store]
    fix: Pass what the lower layer needs as an argument.
```

`owner` says who rules when a law and a task disagree, and each fix line names
them. Left out, it is the repository's owner.

`parts` gives each piece of the code a name, and a law speaks only those
names. A part is one line or a list of them:

| Written | Means |
| --- | --- |
| `./internal/store` | The files right in that directory, or that one file |
| `./internal/...` | That directory and everything below it; `./...` is the whole repository |
| `github.com/lib/pq`, `react`, `hashicorp/aws` | A package by its name, in any toolchain, third-party or the repository's own |
| `github.com/aws/...` | Every package below that name |
| `unit:go-std:net/http` | A package of one toolchain; `unit:go-std:...` is all of it |

A law has a `name`, `says` in one sentence, `fix`, and `from` with one of
three sources: a `decision`, an `escape` (a defect that reached people), or a
`correction` (what a person told an agent to do another way). It holds its
parts to one rule:

| Rule | Holds |
| --- | --- |
| `part` and `uses-only` | The part uses itself, what the rule names, and nothing else, the standard library included |
| `part` and `never-uses` | The part uses nothing the rule names |
| `part` and `used-only-by` | Only the rule's parts, and the part itself, use it |
| `layers` | The parts in order, the top first. A part may use its own layer and any below, and never one above. A layer may be a list |
| `no-cycles` | No module of the parts uses itself through others of them |
| `nothing-new-from` | The linters and scanners it names find nothing new, anywhere in the repository. It takes no part |

Several names in `part` are one part, and may use each other.

Caliper refuses the whole file when one law is wrong, such as one with no
source, and says all that is wrong. A name that leads to no code is noted
under its law. When it is a path, the law reads `not judged in full`, since a
folder that moved would else leave a law that guards nothing. A package
nobody uses is no fault: a law may keep out what never came in.

Caliper also breaks each law on paper, with an import the law should refuse.
A law that no import could break reads `cannot fail`: it guards nothing. An
example is a law that lets the whole repository use a package.

A break is one link: this file uses that package. A link a test makes breaks
no law, since a test may reach what the code it tests may not.

A law for code that breaks it already may name a `ceiling`, the most breaks
it may have. See [Gate a change](#gate-a-change).

### Hold what a checker finds

One kind of law covers every linter and scanner that writes SARIF: for data
flow, known weaknesses in dependencies, secrets, misconfigured
infrastructure, or style. What it found before is held, and a new finding
stops the change.

```yaml
laws:
  - name: nothing-new-from-scanners
    says: A change adds nothing our scanners flag.
    from: { decision: "ADR-20, scan every change" }
    nothing-new-from: [Opengrep, gitleaks]
    fix: Mend what the scanner names, in the change that adds it.
    ceiling: 40
```

- A checker goes by the name it gives itself in its file, at
  `runs[].tool.driver.name`. When none of that name ran, the gate lists the
  ones that did.
- A break is one time a rule was met in one file. A third in a file that had
  two is new. One that moves to another file is new there. Lines that shift
  and a file that is renamed make none. No name holds a line, so a change that
  mends one finding and adds another of the same rule in the same file reads
  as no change.
- A finding in a test counts, unlike a link a test makes.
- A checker with no findings file is never taken for one that found nothing:
  the law reads `not judged in full`, and the gate does not pass.
- No law may name a checker whose first word is Caliper. What the gate writes,
  and what Caliper's AI reviewer finds, stop no change.

The next section says how the gate judges it.

## Gate a change

`caliper gate` stops a change that breaks a law. Run it in the repository's
own check, and in the pipeline that lands a change. It needs no network and
no sign-in: it reads the clone alone.

```sh
caliper gate                               # against the main branch of origin
caliper gate --onto release                # against another branch
caliper gate --sarif dist/caliper.sarif    # and write what it found
```

| It exits | When |
| --- | --- |
| 0 | The change may land |
| 1 | It could not judge, such as when the clone is too shallow |
| 3 | The change may not land |

- It judges the working tree, or HEAD when nothing is edited, against the
  last commit it shares with the branch it lands on. So a break is found
  whichever of the change's commits made it. A commit that has landed is
  judged against its first parent; when one push lands several, name the
  commit before them with `--onto`.
- A new break stops the change, even when the change ends an old one. An old
  break does not. Old breaks are read from the tree the change lands on, never
  from a file, so a change cannot write them.
- A law may name a `ceiling`. The most breaks a change may leave is the lower
  of the ceiling and the count on the tree it lands on, so the limit falls
  with nobody editing the law. The ceiling catches breaks that got onto the
  branch past the gate. Raising it does nothing for the change that does.
- A change that edits a law is judged by the law it met too. When a law must
  change, its owner lands that edit first, alone. A new package may join a
  part, and a folder may move, in the change that makes it.
- `--sarif` writes SARIF 2.1.0: each break, its law, its fix, and whether it is
  `new`, `unchanged`, or `absent` since. An `error` stops the change.
- It needs the history back to that commit. In GitHub Actions, check out with
  `fetch-depth: 0`.

When a law [holds what a checker finds](#hold-what-a-checker-finds), run the
checkers on the change first. The gate runs none itself:

```sh
out=$(mktemp -d)
opengrep scan --enable-interfile --config rules --sarif-output "$out/flow.sarif" .
gitleaks dir . --report-format sarif --report-path "$out/secrets.sarif" --exit-code 0
CALIPER_FINDINGS=$out caliper gate
```

Write the files outside the tree: a scanner of secrets reads every file there,
and may flag its own last report. Let each checker exit 0 on what it finds,
since the gate is what judges it. What is old comes from one of two places:

- **The findings kept with the last landing.** Set `CALIPER_FINDINGS` where
  `caliper keep` runs too, and each landing keeps its own.
- **The same checkers, run on the tree the change lands on.** Name what they
  wrote in `CALIPER_FINDINGS_ONTO`. It wins over what was kept, and it needs
  no notes. It costs a second run, and it is exact: a scanner that learned of
  a weakness last night finds it in both trees, so no change is blamed for it.

```sh
onto=$(mktemp -d) tree=$(mktemp -d)/tree
base=$(git merge-base origin/main HEAD)
[ "$base" != "$(git rev-parse HEAD)" ] || base=HEAD^    # it has landed already
git worktree add --detach "$tree" "$base"
(cd "$tree" && opengrep scan --enable-interfile --config rules --sarif-output "$onto/flow.sarif" .)
(cd "$tree" && gitleaks dir . --report-format sarif --report-path "$onto/secrets.sarif" --exit-code 0)
CALIPER_FINDINGS=$out CALIPER_FINDINGS_ONTO=$onto caliper gate
```

Run each checker from the top of its tree, so its paths start there. Some write
whole paths, so leave that worktree in place until the gate has run. Keep it
out of the folder of findings, which is read to the bottom. The commit must be
the one the gate's first line names, since nothing in SARIF says which it was.

Run this in a clean checkout, as a pipeline does. A scanner that reads files
git ignores finds things there that no commit holds.

- The findings must be of the tree that is judged: the working tree, or HEAD
  when nothing is edited. With none, or with a checker missing, the gate
  exits 1.
- The change that first names a checker in a law is its first look. All it
  finds is held as old, the answer says how much, and a `ceiling` still counts.
  After that, a base with no word from the checker exits 1.
- When a new finding sits in a file the change does not touch, the answer says
  so. The change may feed a value to the code there, or the checker may have
  learned something new, which `CALIPER_FINDINGS_ONTO` tells apart.
- To drop a checker, land the edit to the law first, then stop running it.

What the gate cannot see:

- A change that tells a checker to keep quiet, in the code, in its list of
  ignored findings, or in its rules. Keep those files where only their owners
  change them, as the law file is.
- A landing that kept no findings. The last ones kept still stand, so what was
  mended since reads as old. Run `caliper keep` on each landing, or give
  `CALIPER_FINDINGS_ONTO`.
- Which file a finding is in, when its path leads to none here, as from a
  checker in a container that writes whole paths. The answer counts those.

Where landings keep links or findings (`caliper keep`), the gate trusts
a kept note only when a signer the clone allows signed it. It reads git's own
setting, which no commit can change:

```sh
git config gpg.ssh.allowedSignersFile /etc/acme/allowed_signers
```

## Hold a change to its plan

An agreed plan says which parts a change may touch. When a change carries
one, `caliper gate` stops it (exit 3) as soon as it touches any other part.

`caliper plan` writes the plan down. Whoever agrees signs that text, and a
commit of the change carries it. So the gate reads it from the clone alone,
with no network and no sign-in, and it stays with the change through a
rebase, a merge, and a squash that keeps its messages.

```sh
caliper plan --for SHOP-12 --part ./internal/store --part ./web/... > plan.txt
ssh-keygen -Y sign -n caliper-plan -f ~/.ssh/id_ed25519 plan.txt
git commit --allow-empty -m "chore: plan SHOP-12" -m "$(cat plan.txt plan.txt.sig)"
```

A change that is stopped has two ways on: take it out of those parts, or ask
again. With no `--part`, the plan names just the parts the change touches that
no plan of it names yet. Once that is signed too, the change may touch what
either one names.

```sh
caliper plan --for SHOP-12 > more.txt
```

- A part is named as a [law](#write-a-law) names it. `./internal/store` is the
  files right in that directory, and `./internal/...` is everything below it.
  It may be a part nobody has written yet.
- Every file counts, code or not. One in no package is in the part its
  directory is, and the root is `.`. A file that moved touches the part it left
  and the part it joined, and so does one that is gone the part it was in.
- The gate reads the plan first, so a change is held to it in a repository
  with no laws too.
- A plan counts only when a signer in `gpg.ssh.allowedSignersFile` signed it,
  in the namespace `caliper-plan`. Give the pipeline that setting as well. When
  the list limits a key's `namespaces`, it must name that one. A plan nobody
  allowed signed, or one edited since, stops the gate from judging (exit 1).
- It is agreed to for one change. A plan that already landed names nothing
  for another change that carries it.
- A change with no plan is held to none, and the gate says so.

## Push the numbers to the catalog

`caliper push` sends a few numbers of HEAD to an Orrery hub, the catalog of
what an estate runs. Run it after each landing, and the catalog shows where a
repository's structure stands and which way it moves.

```sh
export ORRERY_URL=https://orrery-ingest.example.com
export ORRERY_TOKEN=...
caliper push            # send them
caliper push --print    # print what would be sent, as JSON, and send nothing
```

`ORRERY_URL` is the address the hub's machines push to. `ORRERY_TOKEN` is the
token of a source there that may write `sw_repository` and `caliper_law`.
Caliper keeps neither. It writes to a repository the hub already has, by its
forge and path in `origin`, such as `github/acme/shop`, and never makes one.

Keep the address as a secret of the pipeline too, or the log of a public
repository shows it.

Run it in a job of its own, beside the path a change lands by. Then no landing
waits for it, and none fails with it. In GitHub Actions:

```yaml
on:
  push:
    branches: [main]
permissions:
  contents: read
concurrency:
  group: numbers
jobs:
  numbers:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v6
        with:
          ref: main
          fetch-depth: 0
      # Where landings keep links or findings (caliper keep). Else leave it out.
      - run: git fetch origin refs/notes/caliper:refs/notes/caliper
      - run: caliper push
        env:
          ORRERY_URL: ${{ secrets.ORRERY_URL }}
          ORRERY_TOKEN: ${{ secrets.ORRERY_TOKEN }}
```

What it sends of the repository:

| Field | Says |
| --- | --- |
| `structure_change_spread` | How many modules a typical change touches |
| `structure_old_breaks` | How many breaks of its laws about structure stand. What a law holds of a checker counts below |
| `structure_hidden_ties` | How many pairs of files often change together with no link |
| `findings_total`, `findings_by_kind` | What its checkers found: a count for each checker and rule. `findings_evidence` says the most met in words |
| `findings_checkers` | The checkers that ran, those that found nothing too. So a clean scan reads as clean, and not as never run |
| `structure_commit` | The commit they were read from |

- Each of the first three comes with `_evidence`, the few worst of what it is
  made of, and `_cut`, the cheapest way known to lower it. Where that way is
  not proven the cheapest, the words say so.
- The hub keeps two years of each number, and draws a year of it by week in
  `_trend`. It keeps a past only for what it works out itself, so Caliper
  writes each number to a field that ends in `_read`, and the hub works out
  the number from it.
- A number that cannot be known is sent as unknown, never as 0. So are the old
  breaks of a repository with no laws, and the findings of one where no checker
  is known to have run.
- Each law goes as a `caliper_law` of its own: what it says, where it comes
  from, its fix, its ceiling, how many breaks it has, and the packages,
  modules, or Terraform roots that break it. What a checker found in no file
  counts on the repository. A law nobody could judge has no number. A law taken out of the law file
  goes missing from the catalog.

It never sends the map: no code, no list of files, symbols, or links, no
author, and none of a checker's words. The evidence and the cut name at most
five things each. Those may be files, and so may be seen by whoever reads the
repository's entry in the catalog.

- To set a budget, fill in `structure_hidden_ties_budget` on the repository's
  page in the catalog, and the same for the other two. It is the most the
  number should be. Then `structure_hidden_ties_light` says if it is on track.
  The budget is the owner's: Caliper never writes one, and gives no verdict.
- Each number is sent as of its commit's own time, so a push that runs late
  overwrites no newer number. The list of laws has no such guard: a late push
  of an older commit can bring a law back until the next one. So check out the
  branch and not the commit, as above.
- It reads all of history, and refuses a clone that is cut off.
- It waits and asks again when the hub is busy or down, for up to five minutes.
  When the hub refuses something, it says what and exits 1, and the laws the
  hub had all stay.
- Where the estate keeps its `sw_repository` in git, the hub takes no fields
  from a push. Add the ones `--print` lists there.

## Review for security flaws

A scanner matches rules. It does not know who may read an order. The plugin
brings a skill, `security-review`, that has a model read the code as an attacker
would and proves what it says. Ask an agent for a security review, or run the
script beside the skill:

```sh
skills/security-review/review.sh --dollars 3          # all of it
skills/security-review/review.sh --dollars 2 --due    # only what changed
```

1. A model starts where requests enter, follows each value and each caller to
   the end, and claims what is wrong, with each step of the path.
2. Caliper checks every step against the code of that commit. A claim with a
   step that is not there is dropped, and only counted.
3. A second model, in a fresh conversation, tries to prove each claim wrong. To
   do so it must name the line that stops it, and Caliper checks that line too.
4. What stands is found. What nobody settled is unsure. Both are kept.

`caliper review` shows the result at no cost: what was found, what is unsure,
what was proved wrong, where requests enter, and each part with the commit and
the day it was last read. A part nobody read says `not read`.

- It costs money, so it does not start without a cap. Each model may go a
  little past its share before it stops.
- It needs `bash`, git, and a `claude` program that can reach a model. On a
  person's machine that is Claude Code, signed in. In a sandbox or a
  [container](#scan-in-a-container) the program needs no sign-in: it takes the
  model from `ANTHROPIC_BASE_URL` and `ANTHROPIC_AUTH_TOKEN`. `CLAUDE` names
  the program when it is not on the path.
- The models read a clean copy of the commit. They may read and search it, and
  not write, run, or fetch anything.
- Run it when you want one, or on a schedule that whoever answers for the
  system sets. With `--due` it reads the entry points that lead to what
  changed, and changed files nobody had read, and spends nothing when there are
  none. `caliper check` says when a change makes a review due.
- A finding stays until the code on its path changes or someone proves it wrong.
  When the code changes, it is unsure until that file is read again. Then it is
  found again, or fixed.
- The result is SARIF, under the name `caliper-reviewer`, in the clone's git
  directory. `--sarif FILE` leaves a copy. `caliper keep` keeps the counts, the
  rules, and what was read with each landing, for every clone. The words of each
  finding stay in the clone that reviewed it.
- It names where a secret sits and leaves out its value.
- It is a model's word, so it stops no change, and no law may name it.
- It misses things. The [known flaws test](#score-a-checker-on-known-flaws)
  says how many, on your own code.

### Turn a fixed flaw into a rule

A model may not find the same flaw twice. A scanner rule finds it every time and
costs nothing to run. So when a flaw is fixed, an agent writes a rule for the
repository's own scanner, and Caliper proves the rule works:

```sh
caliper review                                            # each finding, with its name
skills/security-review/rule.sh --finding CWE-89-1a2b3c4d5e6f rules/orders-query.yaml
```

The script runs the scanner with that rule alone on the commit before the fix
and on the fix. `caliper rule` then refuses a rule unless all of these hold:

- It is a file of the repository, and its text names the finding.
- Before the fix, it finds the flaw on a line of the finding's place or path.
- On the fix, it finds nothing in the whole repository. What it finds there is a
  false alarm or the same flaw in another place, and would stop the change that
  adds the rule.
- The scanner read the code. A comment or an ignore file that hides the flaw is
  no fix, and a file the scanner could not read is no proof.

`--fix` names the commit that fixed it when that is not HEAD, and `--before` the
one before when the fix took several. For a flaw the reviewer did not find,
`--place store/store.go:5-9` says where it was. The scanner is Opengrep, or what
`--scan` says. It calls no model.

The proof is of one flaw, written one way. A rule may still miss the same flaw
written otherwise, so try it on a few other ways first. Nor does the proof cover
the wiring. For the flaw's return to fail a
change, the repository's own scan must read the rule's folder, and a law must
[hold what the scanner finds](#hold-what-a-checker-finds). `caliper rule` says
when no law does. A change that takes the rule away is not stopped, so keep the
rules where only their owners change them.

`caliper review` shows the rule beside its finding, and counts what was fixed
and has none. That proof stays in the clone that made it. The rule is a file, so
it goes wherever the repository does.

## Scan in a container

Each release publishes an image that runs both scans with nobody's machine: the
rules, with Opengrep, and the AI review. It is
`ghcr.io/orchard-suite/caliper:<version>`, for linux/amd64. Take it by its
digest, and check [its signature](#releases) first.

```sh
image=ghcr.io/orchard-suite/caliper@sha256:<digest>
safe="--rm --read-only --tmpfs /tmp --cap-drop ALL --security-opt no-new-privileges"

# Once, and again when the rules' commit moves: fetch the open rules.
docker run $safe -v rules:/cache $image rules

# The rules, with no network. The findings go to out/findings/opengrep.sarif.
docker run $safe --network none -v "$PWD:/code:ro" -v rules:/cache -v "$out:/out" $image scan

# The same, and then its counts to the catalog.
docker run $safe -e ORRERY_URL -e ORRERY_TOKEN \
  -v "$PWD:/code:ro" -v rules:/cache -v "$out:/out" $image scan --push

# The AI review, with a cap. The result goes to out/review.sarif.
docker run $safe -e ANTHROPIC_BASE_URL -e ANTHROPIC_AUTH_TOKEN \
  -v "$PWD:/code:ro" -v "$out:/out" $image review --dollars 3 --due
```

- It runs as user 10001, or any other, with no special rights. The code is
  mounted read-only, and each job works on a copy in `/tmp`. `/out` and `/cache`
  are the only places it writes, so that user must be able to.
- It reads the last commit, never edits. `/code` is a clone with its `.git`, and
  a worktree alone is not one. `--push` needs all of its history.
- **The image holds no key and no sign-in.** The review's `claude` takes the
  model from the two variables, as it does in an agent's sandbox. `ANTHROPIC_BASE_URL`
  may be a gateway that adds the real key, and `ANTHROPIC_AUTH_TOKEN` is then
  whatever that gateway asks for.
- **It holds no scanner rule.** The open rules are fetched at one pinned commit.
  Their license, the Commons Clause, forbids selling them on.
- Mount a folder at `/config` to scan by your own settings. It holds
  `config.json`, a copy of `skills/security-review/scan.json` to change, and
  your own rules in `rules/`. `off` in it names an open rule to leave out, with
  the reason. A repository's own rules, in its `laws/scan/`, run too.
- A rule under `rules/across/` or `laws/scan/across/` follows data from file to
  file, and needs `interfile: true` in its options.
- Ignore files and `nosemgrep` comments in the code count for nothing.
- `scan --push` sends what [`caliper push`](#push-the-numbers-to-the-catalog)
  sends. Keep one `/out` for each repository: a scan then counts what the last
  review found too, and `review --due` knows what was read.
- What `/out` holds says where open flaws are. Guard it.

The scan is a script, `skills/security-review/scan.py`, so the same one runs on
a laptop: `scan.py rules`, then `scan.py findings DIR`.

## Score a checker on known flaws

How many real flaws does your code scanner find, and would an AI reviewer
find the rest? One command answers, on flaws you already know:

```sh
scripts/known-flaws.sh --minutes 20 --dollars 5 known-flaws/made-up.yaml
```

It runs the scanner alone as its rules ship, again with every rule that
follows data told to follow it across files, and then Caliper's own AI reviewer,
as the plugin ships it. It
scores each alone and both together, by language, and names what each missed.
It fetches Opengrep and its open rules at one version each, and keeps them
outside this repository. It needs `jq`, `perl`, Go, and a `claude` program that
can reach a model.

Someone starts it by hand. It refuses to run without a cap on time and on
money, and in a pipeline or a git hook. A run that stopped goes on with the
same `--out`. `--dollars 0` runs the scanner alone.

| File here | Holds |
| --- | --- |
| `known-flaws/made-up.yaml` | Small apps in C#, Go, and TypeScript, one with flaws and one with none in each. They show what a checker can follow |
| `known-flaws/public.yaml` | OWASP Juice Shop, in TypeScript, with its answers taken out before anyone reads it |
| `known-flaws/juliet.yaml` | Two parts of NIST's Juliet suite for C#. No reviewer is asked, since its methods are named `Bad` and `Good` |

A model may have read public code and its answers. So each kind is scored
apart, and only your own code is the grade. Your cases stay with you, in a
file of your own:

```yaml
name: shop
kind: own
hidden: false
cases:
  - name: order-page
    language: go
    repository: ~/source/shop
    fix: 3f1c2ab
    scope: [internal/orders]
    flaws:
      - name: orders-of-others
        says: Anyone signed in reads another customer's order, because nobody checks whose it is.
        cwe: [CWE-639, CWE-862]
        at: ["internal/orders/page.go:40-58"]
```

- A case is the code at the commit before `fix`. With `state: fixed` it is the
  code at the fix, and its places go under `safe`: naming that flaw there is a
  false alarm.
- A finding counts when it is on a flaw's lines, or its path passes through
  them, and it shares one of the flaw's weaknesses (CWE). A finding about
  nothing in the file is counted as not judged, since it may be real.
- Put half of your cases in a file with `hidden: true`, in each language. The
  score counts them and never names what was missed there. Without them
  `caliper grade` gives no grade.
- Whoever tunes a reviewer passes `--open`, which leaves the hidden cases out,
  and never opens that file. Nothing locks it.
- A scan across files takes long on a large TypeScript repository: the engine
  searches again for each rule. Such a case can name the folders to lay out, as
  `only: [packages/shop/src]`. The run gives each rule 20 seconds across files,
  and the score says how many times the scanner gave something up.
- To score another checker, leave its SARIF as `<name>.sarif` beside each case
  the run laid out, and ask `caliper grade --score` again. A reviewer's file is
  `reviewer.sarif`.

## What it holds to

- It ships no rule and gives code no score. A repository's rules are its own.
  The one thing it scores is a [checker](#score-a-checker-on-known-flaws).
- Nothing requires it.
- It writes no reader for Python. A Python repository still gets what the
  readers for every language give.

## Build it

It needs Go, at the version `go.mod` names.

```sh
make build    # dist/caliper
make check    # the whole check: format, vet, and tests
make plugin   # the plugin as a release ships it; claude --plugin-dir . runs it
```

## Releases

A release builds each program once and publishes the same files four ways:

| What | Where |
| --- | --- |
| The program for each system, with `SHA256SUMS` | The release's files, and one signed artifact, `ghcr.io/orchard-suite/caliper:cli-<version>` |
| The plugin, a zip that holds those very programs and their sums in `bin/SHA256SUMS` | The release's files, and one signed artifact, `ghcr.io/orchard-suite/caliper:plugin-<version>` |
| The [image that scans](#scan-in-a-container), which holds the program for linux/amd64 | One signed image with an SBOM, `ghcr.io/orchard-suite/caliper:<version>` |

All three are signed with no key, by this repository's own build:

```sh
cosign verify ghcr.io/orchard-suite/caliper:plugin-<version> \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity https://github.com/orchard-suite/caliper/.github/workflows/build.yml@refs/heads/main
```

The branch `released` moves to a release only once all are published and
signed. Follow it, never the newest tag.

**In a pipeline**, take `cli-<version>` at the version the plugin has. A
check there and an agent on a laptop then run the same program, byte for
byte: `caliper version` says the version, and the sums prove the file.

## License

MIT. See `LICENSE`.
