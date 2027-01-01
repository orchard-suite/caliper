#!/usr/bin/env bash
# Reviews a repository for security flaws: one model claims, Caliper checks each
# claim against the code, and a second model tries to prove each one wrong.
# Caliper itself calls no model, so this script does. It must run with the bash
# of macOS, which is 3.2, and with nothing but git and the model's own program.
set -euo pipefail

usage() {
  cat <<'USAGE'
Usage: review.sh --dollars N [flags]

  --dollars N         the most the two models may cost together
  --repo DIR          the repository to review (the folder you are in)
  --at REV            the commit to review (HEAD)
  --due               review only what changed since it was read, and spend
                      nothing when that is nothing
  --scope "PATH ..."  review only the entry points in these files and folders
  --sarif FILE        write what was found to this file too, in SARIF
  --model NAME        the model that reviews (claude-opus-5-6)
  --second-model NAME the model that tries to prove it wrong (the same one)
  --out DIR           keep what each model said here; it may quote the code

CALIPER names the caliper to ask, and CLAUDE the program that runs the model.
USAGE
}
fail() { echo "security-review: $*" >&2; exit 1; }
refuse() { echo "security-review: $*" >&2; usage >&2; exit 2; }

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
dollars='' repo=. at=HEAD due='' scope='' sarif='' model=claude-opus-5-6 second='' out=''
while [ $# -gt 0 ]; do
  case $1 in
    --due) due=yes; shift; continue ;;
    -h | --help) usage; exit 0 ;;
    --dollars | --repo | --at | --scope | --sarif | --model | --second-model | --out)
      [ $# -ge 2 ] && [ -n "$2" ] || refuse "$1 takes a value" ;;
    *) refuse "it knows no $1" ;;
  esac
  case $1 in
    --dollars) dollars=$2 ;;
    --repo) repo=$2 ;;
    --at) at=$2 ;;
    --scope) scope=$2 ;;
    --sarif) sarif=$2 ;;
    --model) model=$2 ;;
    --second-model) second=$2 ;;
    --out) out=$2 ;;
  esac
  shift 2
done
[[ $dollars =~ ^[0-9]+([.][0-9]+)?$ ]] && awk -v d="$dollars" 'BEGIN { exit !(d > 0) }' ||
  refuse "set a cap on what it may cost first, with --dollars"
[ -z "$due" ] || [ -z "$scope" ] || refuse "--due works the scope out, so it takes no --scope"
second=${second:-$model}

caliper=${CALIPER:-$here/../../bin/caliper}
command -v "$caliper" > /dev/null || fail "there is no caliper at $caliper"
claude=${CLAUDE:-claude}
command -v "$claude" > /dev/null || claude=${CLAUDE_CODE_EXECPATH:-}
[ -n "$claude" ] && command -v "$claude" > /dev/null || fail "it runs the model with the claude program, which is not here; name it in CLAUDE"

# A path as the programs of this system write it.
native() { if command -v cygpath > /dev/null; then cygpath -m "$1"; else printf '%s' "$1"; fi; }
top=$(git -C "$repo" rev-parse --show-toplevel) || fail "$repo is no git repository"
commit=$(git -C "$top" rev-parse --verify --quiet "$at^{commit}") || fail "$at names no commit here"
[ "$at" != HEAD ] || [ -z "$(git -C "$top" status --porcelain)" ] ||
  echo "security-review: the edits that are not committed are not read" >&2
[ -z "$sarif" ] || { mkdir -p "$(dirname "$sarif")"; sarif=$(cd "$(dirname "$sarif")" && pwd)/$(basename "$sarif"); }

temp=$(mktemp -d)
# The models read a clean tree of the commit: no edit, and no file git does not
# hold, such as one of secrets.
tree=$temp/tree
clean() {
  git -C "$top" worktree remove --force "$tree" > /dev/null 2>&1 || true
  rm -rf "$temp"
}
trap clean EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
if [ -n "$out" ]; then mkdir -p "$out"; out=$(cd "$out" && pwd); else out=$temp; fi
git -C "$top" -c core.hooksPath=/dev/null worktree add --quiet --detach "$tree" "$commit"
ask() { "$caliper" review --repo "$(native "$tree")" "$@"; }

if [ -n "$due" ]; then
  scope=$(ask --due)
  if [ -z "$scope" ]; then
    echo "Nothing that requests reach has changed since it was reviewed, so nothing was asked of a model."
    exit 0
  fi
  [ "$scope" != . ] || scope=''
fi

# Each model may read and search the tree. It may not write, run, or fetch. Safe
# mode leaves out what the repository says an agent should do, and every server
# of tools. dontAsk refuses what lies outside the tree.
# converse NAME MODEL DOLLARS SCHEMA holds one conversation, with the prompt on
# standard input, and keeps all of it.
converse() {
  (cd "$tree" && "$claude" -p --model "$2" --safe-mode --strict-mcp-config \
    --permission-mode dontAsk --no-session-persistence --tools Read,Grep,Glob \
    --max-budget-usd "$3" --output-format stream-json --verbose --json-schema "$4") > "$out/$1.jsonl" 2> "$out/$1.log"
}
# cost NAME answers what a conversation cost, and nothing when it has no bill.
cost() { sed -n 's/.*"total_cost_usd": *\([0-9.eE+-]*\).*/\1/p' "$out/$1.jsonl" | tail -n 1; }

line='"file":{"type":"string"},"line":{"type":"integer"},"code":{"type":"string"}'
step='{"type":"object","required":["file","line","code","does"],"properties":{'$line',"does":{"type":"string"}}}'
claims='{"type":"object","required":["entries","findings"],"properties":{"entries":{"type":"array","items":'$step'},
  "findings":{"type":"array","items":{"type":"object","required":["cwe","says","gains","at","path"],"properties":{
  "cwe":{"type":"array","items":{"type":"integer"}},"says":{"type":"string"},"gains":{"type":"string"},
  "at":{"type":"object","required":["file","first_line","last_line"],"properties":{"file":{"type":"string"},
  "first_line":{"type":"integer"},"last_line":{"type":"integer"}}},"path":{"type":"array","items":'$step'}}}}}}'
verdicts='{"type":"object","required":["verdicts"],"properties":{"verdicts":{"type":"array","items":{"type":"object",
  "required":["id","verdict","why"],"properties":{"id":{"type":"string"},"verdict":{"type":"string","enum":["wrong","stands","unsure"]},
  "why":{"type":"string"},"guard":{"type":"object","required":["file","line","code"],"properties":{'$line'}}}}}}}'

first=$(awk -v d="$dollars" 'BEGIN { printf "%.2f", d * 0.65 }')
{
  cat "$here/method.md"
  # A model that meets its cap while it still reads leaves nothing. One file
  # comes to about four cents, with the thinking and the answer it leads to.
  printf '\n## How much to read\n\nYou have the means to open about %s files. The ones you were told to\nreview come first, whole. Then choose by what an attacker would want. Open\nseveral at once, and answer before you run out. Say nothing of what\nyou did not reach: a program tells that from what you opened.\n' \
    "$(awk -v f="$first" 'BEGIN { n = int(f / 0.045); print (n < 3 ? 3 : n) }')"
  printf '\n## What to review\n\n'
  if [ -z "$scope" ]; then
    echo "All of it. Find every entry point you can. Put the ones a stranger can reach first."
  elif [ -n "$due" ]; then
    printf 'These files changed since they were reviewed, or lead to code that did. Open\neach one, find the entry points in or above it, and follow those:\n\n%s\n' "$scope"
  else
    printf 'The entry points in or above these files and folders, and all they lead to:\n\n'
    # shellcheck disable=SC2086 # the paths are words of one text
    (set -f; printf '%s\n' $scope)
  fi
  printf '\n## The map\n\n'
  "$caliper" shape --repo "$(native "$tree")" || echo "There is none for this code."
} > "$temp/method"
echo "security-review: reading $(git -C "$top" rev-parse --short "$commit"), for at most \$$dollars" >&2
began=$(date +%s)
converse claims "$model" "$first" "$claims" < "$temp/method" || true
spent=$(cost claims)
spent=${spent:-$first}
if ! asked=$(ask --claims "$out/claims.jsonl" --ask "$temp/questions.json"); then
  [ ! -s "$out/claims.log" ] || tail -n 3 "$out/claims.log" >&2
  fail "the first pass gave nothing to keep; it cost \$$spent"
fi

settled=()
if [ "$asked" -gt 0 ]; then
  rest=$(awk -v d="$dollars" -v s="$spent" 'BEGIN { printf "%.2f", d - s }')
  echo "security-review: $asked claims hold to the code; a second model now tries to prove each one wrong" >&2
  if awk -v r="$rest" 'BEGIN { exit !(r >= 0.05) }'; then
    { cat "$here/refute.md"; printf '\n## The claims\n\n'; cat "$temp/questions.json"; } > "$temp/refute"
    converse verdicts "$second" "$rest" "$verdicts" < "$temp/refute" || true
    settled=(--verdicts "$out/verdicts.jsonl")
    more=$(cost verdicts)
    spent=$(awk -v s="$spent" -v m="${more:-$rest}" 'BEGIN { print s + m }')
  else
    echo "security-review: the first pass left no money for a second, so every claim is unsure" >&2
  fi
fi
[ -z "$sarif" ] || settled+=(--sarif "$(native "$sarif")")
known=$(ask --claims "$out/claims.jsonl" ${settled[@]+"${settled[@]}"})
# The tree is gone in a moment, and the next page reads as well from the
# repository.
printf '%s\n' "${known//"$(native "$tree")"/$(printf '%q' "$(native "$top")")}"
printf 'It took %d seconds and cost $%.2f of its $%s.\n' "$(($(date +%s) - began))" "$spent" "$dollars"
