# AGENTS.md

Caliper is the suite's architecture analyzer: one Go program that reads a
checkout and says how its code depends on itself. It is in the shed:
installed on machines, not a member. `README.md` says what it does today.

## Layout

| Path | Holds |
| --- | --- |
| `cmd/caliper` | The program's entry point |
| `internal/cli` | The commands, the server of agent tools over them, and the test that holds them to `orrery.yaml` |
| `internal/history` | The history engine: which module a file is in, and what the changes say of each |
| `internal/ties` | The ties engine: what a name means, what uses a part, what it uses, which laws bind it, and what a change to it reaches |
| `internal/checkers` | The checkers engine: the list of free checkers, which of them fit a repository, and which have reported |
| `internal/graph` | The graph engine: which part uses which at one size of part, the cycles, the cheapest cut, and the layers |
| `internal/delta` | The delta engine: every fact that is new, gone, or changed between two maps, the same for two layouts, what a change does to each law, and which parts it touched past its plan |
| `internal/laws` | The law engine: reads the law file, and says which links break each law and which laws bind a part. It also proves each law can fail, by breaking it on paper |
| `internal/numbers` | The numbers engine: three numbers of a repository's structure with the cheapest cut of each, its findings by kind, and how each law stands |
| `internal/hub` | What a push to an Orrery hub holds, and the client that sends it. The only code that reaches a network |
| `internal/sarif` | Writes what the gate found, and what the AI reviewer did, in SARIF, the standard format for findings |
| `internal/review` | The engine behind the AI reviewer: holds each claim of a model to the code, settles it by what a second model said, and says which parts were read and which are due. It calls no model |
| `skills/security-review` | The skill, the two prompts that are the reviewer's method, the script that runs both models, and the one that runs the scanner to prove a rule |
| `skills/security-review/scan.py`, `scan.json` | The rule scan: runs Opengrep on a commit by the open rules, an organization's, and the repository's, and its default settings |
| `Dockerfile`, `image/job.sh` | The image a release publishes, which runs both scans in a container, and what it does with what is mounted |
| `internal/grade` | The engine that scores checkers on flaws whose answers are known: reads the case files, finds each answer in the code, and holds findings against them |
| `internal/whatif` | The what-if engine: adds or moves a link on paper, and asks the law engine and the graph engine again |
| `laws/caliper.yaml` | Caliper's own structure laws, each with the decision it comes from. This folder is the law path |
| `internal/facts` | The map: every kind of fact, and the name each one keeps |
| `internal/read` | Fills the map at a commit, asks the readers, and carries facts from one commit to another. Holds the history and size readers, one reader for each language, and the reader of findings files |
| `internal/terraform` | What Terraform code, an `infra.yaml`, a company's list of roots, and the records of what each apply resolved say, from their text alone |
| `internal/typescript` | What the TypeScript reader knows of the language: it finds imports in text and works out where each one leads |
| `internal/git` | The only code that runs git: files, their lines, where each one moved, and what each commit touched |
| `internal/cache` | Answers kept on disk, in the clone's git directory |
| `internal/gittest` | Makes up small repositories for tests |
| `.claude-plugin`, `bin` | The agent plugin: its manifest, which names the server of agent tools, and the launchers. A `.mcp.json` at the root would load as this checkout's own, so there is none |
| `scripts/plugin-programs.sh` | Packs a release's built programs into the plugin |
| `known-flaws`, `scripts/known-flaws.sh` | The made-up and public cases, and the script that runs a scanner and an AI reviewer on them under a cap on time and money |
| `internal/plugin` | The test that starts the plugin as an agent's runtime does |
| `orrery.yaml` | The program, its domains, and each feature that has shipped |
| `vantage.yaml` | Where its decisions, its roadmap, and its documents live |

## Rules

The design is Orchard decision 0083. These are the parts a change here
meets first:

- Which package may use which is in `laws/caliper.yaml`, and `make check`
  fails on a break with the law's fix line. Never edit a law in the change it
  judges: when a law and the work disagree, stop and ask the owner. The one
  edit that is yours is adding a new package to the part it belongs to, which
  a test asks for.
- A door is a command, an agent tool, a hook, or the gate.
- A law file is refused whole when one law in it is wrong. A name in a law
  that leads to no code is a `laws.Doubt`, never silence: a law that guards
  nothing must not read as kept.
- One kind of rule holds every checker (`laws.NothingNew`). Never add one for a
  tool or a kind of finding. It refuses a checker whose first word is Caliper,
  so the AI reviewer's findings go by such a name and gate nothing.
- A law's proof is worked out from the law and the map (`laws.File.Prove`), so
  a new law needs no test of its own. A new kind of rule needs its case in
  `prover.breaks`, or every law of that kind reads as one that cannot fail.
- What a name in an import leads to is its language reader's to say
  (`Reader.Draft`), for a file that may not be written yet. A test writes the
  same import for real and holds the two answers equal.
- A break is one link, or one time a checker's rule was met in one place. It
  is named by its law and the link's own name, or the finding's and its count
  there, so breaks of two commits compare by name, in `delta.Effects` alone. It judges the
  older tree under the names its files had then, never the carried map: a
  file that moves into a law's reach breaks that law anew. A check on paper
  and one of a change already made both ask it.
- The gate judges a change by the tree it lands on (`Checkout.LandsOn`), and
  `delta.AtGate` alone says what stops it. It fails closed: what it cannot
  read or trust is an error, never a pass. It asks for a `Guarded` checkout,
  so a kept note counts only when an allowed signer signed it.
- A change is judged by the laws it met and by its own (`File.Joined`), so an
  edit to a law passes nothing in the change that makes it.
- The last release and this build must judge the same change alike
  (`internal/cli/released_test.go`, which builds the release from this
  repository's history). When a change means to judge another way, list what
  differs in `onPurpose`, under that release's version.
- A change's plan rides in its own commits as a signed text
  (`read.ChangePlan`), never in a file or a note: a file would clash between
  changes, and a rebase would leave a note behind. The reader answers the
  parts it names, and `delta.AtGate` says which parts are past it. A plan that
  does not check out is an error, never a change with no plan. It is no part
  of the plans reader, whose plans are Terraform's.
- Exit code 3 is the gate's alone. Every other command answers a break and
  exits 0.
- A name in the map never holds a line number. A renamed file keeps its
  facts through `read.Carry`, so compare two commits only after it.
- What a file says is kept by what it holds, through `parse` in
  `internal/read/source.go`, so a tree costs only the files that changed. Raise
  the version it is given when the same text would say something else, beside
  the `Reader`'s own.
- The edit hook is `caliper hook`, named in `.claude-plugin/plugin.json`. It
  asks `target.effect`, as `caliper check` does, and what it told an agent is
  kept apart from every answer (`read.Told`). It tells each break once, and it
  has one second, which a test holds it to on a fixed tree.
- A reader whose answer follows from the commit alone is a `read.Reader`,
  and is cached. Raise its `Version` when it would answer another way.
  Facts git cannot give again (coverage, findings, owners, plans, traces)
  join through `Map.Merge` and never enter the cache.
- What git cannot give again is kept with each landing, as a signed note
  under `read.KeptRef`. `caliper keep` prints its text and the lander signs
  and pushes it: Caliper holds no key. A new kind of such a fact (coverage,
  findings, traces) joins what `Checkout.Keep` encodes, never a second note.
  Old notes must read back at every later version (`facts.Format`).
- What a drop reader is brought speaks for the working tree and HEAD alone.
  Any other commit gets what was kept (`Checkout.Plans`). Findings are of
  files, so they speak for one tree: the edits where there are any, and else
  HEAD. What was kept of a file is carried to the commit asked for
  (`Checkout.landed`).
- A command that tells of findings sets `target.findings`. Any other never
  reads the file, so neither its size nor a fault in it costs the edit hook.
  The gate, `caliper laws`, and `caliper check` of a made change set it only
  when a law names a checker. Paper and the hook ask `File.Structure`, which
  leaves those laws out.
- The gate takes what a checker finds now from `CALIPER_FINDINGS` alone, never
  from a note: a landing nobody brought findings to keeps the last ones, so a
  note cannot say they are of its own tree. `CALIPER_FINDINGS_ONTO` speaks
  for the commit a change lands on, for the gate alone.
- A findings file that does not tell all is an error. A checker that ran and
  found nothing leaves `facts.KindRan`; without it, what it finds is not
  known, which is never the same as none.
- A checker joins the list in `internal/checkers/list.go` only after someone ran
  its command and Caliper read the file it left. Its `Driver` is the name in
  that file, copied exactly, or Caliper never sees that it reported.
- The first-run line of `caliper shape` and `caliper hot` reads the last kept
  note and never the findings file, and a fault in the note costs only the
  line. The edit hook asks for neither.
- A finding keeps its checker, its rule, and a count, never the checker's
  message: a message may quote a secret, and a note is pushed.
- The map holds each commit as a change, never a count worked out from
  them. How often a file changed, who changed it, and which files change
  together are read from the changes by an engine.
- A reader of a language joins `read.Code`, and every command then asks it.
  It puts only files of its own language in its units.
- A link is kept once, between the smallest parts its reader knows. An
  engine works out what a unit uses from its files, through `Part.In`.
- The Go reader is held to `go list` by a test, on made-up code and on
  Caliper's own. It never runs Go itself: `go list` answers for one system
  and one set of tags.
- A Terraform root is named as the Orrery catalog names it, so numbers join
  that record.
- The order of Terraform roots comes from a company's own list, never from
  this repository, and joins the map after the readers, in
  `read.RootOrder`.
- An answer that follows from more than the commit says so in
  `Reader.Given`, which is part of its cache key.
- `internal/typescript` reads tokens and builds no tree. After a change to
  it, compare its imports with the TypeScript compiler's own on a large
  checkout, by hand: they agreed on every one when it was written.
- An engine takes a map and answers a value. It prints nothing.
- Which module a file is in is answered in one place, `history.Modules`. A
  unit that holds many directories, such as an npm package, is a wide one
  (`facts.ID.Wide`) and no module.
- Two trees are compared in one place, `internal/delta`. Carry the older map
  first: `Kept` compares by name, and `Lost` holds what went with files that
  are gone.
- The links that point up in the layers are the links to cut, worked out
  once in `Graph.Layers`. A cycle over `exactParts` gets a good cut that is
  not proven, so say so wherever it shows.
- What "often change together" means, and which link explains a pair, is
  in `internal/history/together.go`. A change to either breaks the count's
  comparison with its own past, so it is a decision, never a tune.
- A command that reads the map takes its flags from `newTarget` and prints
  through `page`, which holds the answer's size limit and names the call
  that reads more. Pin that call to the commit it answered for.
- A file is followed through history in one place, `trace` in
  `internal/git`.
- What leaves a checkout is what `hub.Push` lists: counts, laws, the parts
  that break one, and a handful of names in the evidence and the cut. Never a
  list of files, symbols, or links. A number nobody can know is sent as null,
  never as 0.
- A field is offered to the hub and written in one place, `internal/hub`, and a
  test holds the two together. Budgets are the owner's: offer one, never write
  one.
- Caliper ships no rule and gives code no score. `caliper grade` scores
  checkers, and the rules in `known-flaws/rules` are for its made-up apps alone.
- The program runs no checker, so `scripts/known-flaws.sh` does. It costs money:
  nothing that runs on its own (the check, a landing, a workflow, a release) may
  name it, which a test holds.
- A case of an organization's own code never joins this repository, and neither
  do the open scanner rules, whose license forbids selling them on.
- A score says what it leaves out. A case a checker did not read is named with
  why, never passed over, and a hidden answer is counted and never named.
- The AI reviewer's model is run by `skills/security-review/review.sh`, never by
  the program. What a model says is a claim: `review.Start` holds each step to
  the code of the commit, and `Settle` takes a claim as proved wrong only on a
  line that is there. A claim that fails is counted and never shown.
- A finding's name (`Claim.Name`) is worked out once and kept, since rules in
  other repositories hold it. Never work it out another way, or from the code as
  it now is.
- A rule for a fixed flaw is proved by `review.Prove` alone, from what
  `skills/security-review/rule.sh` had the scanner find on two commits. What the
  scanner could not read, or was told to keep quiet about, is never a pass.
- The reviewer's two prompts are its method. A change to either raises
  `review.Method`, which a test asks for, and makes every part due again. Score
  it on the known flaws test before it lands.
- What was read is a fact (`facts.Look`): the part, how, by which method, at
  which commit, and when. It is read from the transcript's own tool calls, never
  from the model's word. A part with no look was not read, and says so.
- A command that tells of the reviewer sets `target.reviews`. The gate never
  does. A fault in the reviewer's record is a warning and fails nothing else.
- The image (`Dockerfile`) holds no key, no sign-in, and no scanner rule. A
  release's image carries the program that release built (`RELEASE`), never a
  second build. Its job script works on a copy, since `/code` is read-only, and
  starts no scanner and no model with the catalog's token.
- `scan.py` finds the same in the image and on a laptop, by one set of settings.
  After a change to it, or to the scanner's version, scan a real repository both
  ways and compare: the check has no container.
- One reader reads SARIF, `internal/read/sarif.go`, for the map and for a grade.
- A command becomes an agent's tool by the `tool` words on its line in
  `commands`. The tool carries the program's name, such as `caliper_ties`,
  takes the command's own flags, and runs the command. Never write a second
  answer for agents. A generic word is fine as a verb here, such as
  `caliper ties`.
- A tool's words and a whole question on a fixed tree each have a budget in
  characters, held in `internal/cli/mcp_test.go`.
- With no `--at`, a command reads the working tree, which `internal/git`
  hands over as a commit in a store of its own. Nothing is written to the
  person's repository but the cache, and no map or answer that follows from
  edits is cached. A reader of past commits sets `Past`, so edits never count as one.
- Which files are tests is a fact the language's reader writes
  (`facts.KindTest`). An engine never tells a test by its name.
- Go from a file to what stands for it through `history.Modules`: a unit
  may be a whole system, and then its files stand for themselves.
- Installing the plugin is the whole install. The launcher starts a program
  the release packed, and never builds, fetches, or looks for another. A new
  hook or skill joins the plugin, and its files join `files` in
  `.github/workflows/build.yml`.
- A release builds each program once. The plugin packs those files in the
  same job, so an agent and a pipeline run one program.
- A feature is declared in `orrery.yaml` in the commit that ships it, with
  every door to it, and never before. A new command with no feature fails
  the check.
- This repository names no estate: no company, no household, no person.
  Tests and docs use `example.com`, `acme`, and "a user". hedge checks
  every write, commit, and push.

## Build and install

`make build` writes `dist/caliper`. `make` also installs it into
`~/.local/bin`, for work on Caliper itself. `make plugin` packs the plugin in
place, and `claude --plugin-dir .` runs it. It needs only Go, at the
version `go.mod` names. No cgo: a release builds every system from one
Linux runner.

## Check

`make check` runs gofmt, vet for macOS, Linux, and Windows, and every
test. It has one minute for all of it, and nothing in it calls a model.
Speed at size is timed by hand on a large checkout, never in the check; the
check times only a small fixed tree.

## Delivery

Agents push to main. Land with `make land`. Commit as
`<type>(caliper): <description>`. CI tests on GitHub's hosted runners,
versions, and publishes the program and the plugin, both signed, for macOS,
Linux, and Windows on amd64 and arm64, and the signed image for linux/amd64. The branch `released` moves last. Never
version by hand.
