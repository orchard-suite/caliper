# AGENTS.md

Caliper is the suite's architecture analyzer: one Go program that reads a
checkout and says how its code depends on itself. It is in the shed:
installed on machines, not a member. `README.md` says what it does today.

## Layout

| Path | Holds |
| --- | --- |
| `cmd/caliper` | The program's entry point |
| `internal/cli` | The commands, and the test that holds them to `orrery.yaml` |
| `orrery.yaml` | The program, its domains, and each feature that has shipped |
| `vantage.yaml` | Where its decisions, its roadmap, and its documents live |

## Rules

The design is Orchard decision 0083. These are the parts a change here
meets first:

- A reader measures and never judges. A door (a command, an agent tool, a
  hook, the gate) holds no logic: it asks an engine and prints the answer.
- Caliper ships no rule and gives no score.
- A tool for an agent carries the program's name, such as `caliper_ties`.
  A generic word is fine as a verb here, such as `caliper ties`.
- A feature is declared in `orrery.yaml` in the commit that ships it, with
  every door to it, and never before. A new command with no feature fails
  the check.
- This repository names no estate: no company, no household, no person.
  Tests and docs use `example.com`, `acme`, and "a user". hedge checks
  every write, commit, and push.

## Build and install

`make build` writes `dist/caliper`. `make` also installs it into
`~/.local/bin`, for work on Caliper itself. It needs only Go, at the
version `go.mod` names. No cgo: a release builds every system from one
Linux runner.

## Check

`make check` runs gofmt, vet for macOS, Linux, and Windows, and every
test. It has one minute for all of it, and nothing in it calls a model.

## Delivery

Agents push to main. Land with `make land`. Commit as
`<type>(caliper): <description>`. CI tests on GitHub's hosted runners,
versions, and publishes signed binaries for macOS, Linux, and Windows on
amd64 and arm64; never version by hand.
