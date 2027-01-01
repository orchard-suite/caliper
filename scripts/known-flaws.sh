#!/usr/bin/env bash
# Scores a code scanner, an AI reviewer, and both on flaws whose answers are
# known. Someone starts it by hand. It is no part of the check, a landing, or a
# release, and it stops at the cap on time and money it is given.
#
# Caliper lays the cases out and scores what was left. This script runs the
# checkers between the two, because Caliper runs none.
set -euo pipefail

usage() {
  cat >&2 <<'USAGE'
Usage: scripts/known-flaws.sh --minutes N --dollars N [flags] FILE...

Each FILE holds cases: known-flaws/made-up.yaml, known-flaws/public.yaml, and
known-flaws/juliet.yaml are here, and an organization keeps its own elsewhere.

  --minutes N   the most time the whole run may take
  --dollars N   the most the AI reviewer may cost; 0 runs no reviewer
  --reviews N   the most cases to ask the reviewer of (12)
  --rules DIR   your own scanner rules, scored as one more checker
  --open        leave the hidden cases out, to tune a reviewer; no grade
  --out DIR     where the run is kept; one that stopped goes on from there
USAGE
  exit 2
}

here=$(cd "$(dirname "$0")/.." && pwd)
minutes='' dollars='' reviews=12 rules='' open='' out=''
while [ $# -gt 0 ]; do
  case $1 in
    --minutes) minutes=${2:-}; shift 2 || usage ;;
    --dollars) dollars=${2:-}; shift 2 || usage ;;
    --reviews) reviews=${2:-}; shift 2 || usage ;;
    --rules) rules=${2:-}; shift 2 || usage ;;
    --out) out=${2:-}; shift 2 || usage ;;
    --open) open=--open; shift ;;
    -*) usage ;;
    *) break ;;
  esac
done
number='^[0-9]+([.][0-9]+)?$'
if ! [[ $minutes =~ $number && $dollars =~ $number && $reviews =~ ^[0-9]+$ ]] || [ $# -eq 0 ]; then
  echo "known-flaws: set a cap first: --minutes and --dollars, then name the files of cases" >&2
  usage
fi
# A build or a hook would pay for a run on every change.
if [ -n "${CI:-}${GIT_DIR:-}${GIT_INDEX_FILE:-}" ]; then
  echo "known-flaws: it is started by hand, never by a pipeline or a git hook" >&2
  exit 1
fi
for need in jq perl go; do
  command -v "$need" >/dev/null || { echo "known-flaws: it needs $need" >&2; exit 1; }
done
[ -z "$rules" ] || rules=$(cd "$rules" && pwd)
began=$(date +%s)
deadline=$(awk -v b="$began" -v m="$minutes" 'BEGIN { printf "%d", b + m * 60 }')
left() { echo $((deadline - $(date +%s))); }
timed_out='the run reached its cap on time'

# within SECONDS COMMAND... ends the command, and all it started, on time.
within() {
  perl -e '
    my $most = shift; my $child = fork();
    if (!$child) { setpgrp(0, 0); exec @ARGV or exit 127 }
    setpgrp($child, $child); # here too, since the child may not have yet when the time is up
    for my $s (qw(INT TERM)) { $SIG{$s} = sub { kill "TERM", -$child; exit 130 } }
    $SIG{ALRM} = sub { kill "TERM", -$child; sleep 2; kill "KILL", -$child; waitpid($child, 0); exit 124 };
    alarm($most); waitpid($child, 0); exit($? & 127 ? 1 : $? >> 8)' "$@"
}

# What is fetched, each at one version, so two runs read the same. Each is put
# together somewhere else and moved in whole, so what is here is complete.
store=${KNOWN_FLAWS_STORE:-${XDG_CACHE_HOME:-$HOME/.cache}/caliper/known-flaws}
scanner_version=2.3.0
rules_commit=f1d2b562b414783763fd02a6ed2736eaed622efa
juice_commit=2ce4a9b3f6eabb27affe2cdb80cee71958142ac2
juliet_sum=2e6dbac4741fb020a0b1c2db69e98aed165987df2bd70bd51f7c8c5302c8e8f8
mkdir -p "$store"

# fetch URL SHA256 FILE
fetch() {
  curl -fsSL -o "$3" "$1"
  echo "$2  $3" | shasum -a 256 -c - >/dev/null
}

# at_commit DIR REPOSITORY COMMIT fetches one commit, once.
at_commit() {
  local part
  [ ! -d "$store/$1" ] || return 0
  part=$(mktemp -d)
  git init -q "$part/git"
  git -C "$part/git" fetch -q --depth 1 "https://github.com/$2" "$3"
  mkdir "$part/tree"
  git -C "$part/git" archive FETCH_HEAD | tar -x -C "$part/tree"
  mv "$part/tree" "$store/$1"
}

scanner=${OPENGREP:-$store/opengrep-$scanner_version}
if [ ! -x "$scanner" ]; then
  case $(uname -s)-$(uname -m) in
    Darwin-arm64) asset=opengrep_osx_arm64 sum=c402e38a0c79ce4bc5c809a4fa32763a88177917e8fdb55a6f92da1603ffa8ce ;;
    *) echo "known-flaws: install Opengrep $scanner_version and name it in OPENGREP; only macOS on arm64 is fetched" >&2; exit 1 ;;
  esac
  part=$(mktemp -d)
  fetch "https://github.com/opengrep/opengrep/releases/download/v$scanner_version/$asset" "$sum" "$part/opengrep"
  chmod +x "$part/opengrep"
  mv "$part/opengrep" "$scanner"
fi
shipped=$store/rules-$rules_commit
at_commit "rules-$rules_commit" opengrep/opengrep-rules "$rules_commit"
if grep -q 'folder: juice' "$@"; then
  at_commit "juice-$juice_commit" juice-shop/juice-shop "$juice_commit"
  ln -sfn "juice-$juice_commit" "$store/juice"
fi
if grep -q 'folder: juliet' "$@" && [ ! -d "$store/juliet" ]; then
  part=$(mktemp -d)
  fetch https://samate.nist.gov/SARD/downloads/test-suites/2020-08-01-juliet-test-suite-for-csharp-v1-3.zip "$juliet_sum" "$part/juliet.zip"
  unzip -q -d "$part/juliet" "$part/juliet.zip"
  mv "$part/juliet" "$store/juliet"
fi

# The same rules, with every one that follows data told to follow it across
# files. The engine does so only for a rule that asks.
crossing=$shipped-cross
if [ ! -d "$crossing" ]; then
  part=$(mktemp -d)
  cp -R "$shipped" "$part/rules"
  find "$part/rules" -name '*.yaml' -type f -print0 | xargs -0 perl -0777 -pi -e '
    s{^(\ *)-\ (?:(?!^\1-\ ).)*}{
      my ($rule, $in) = ($&, "$1  ");
      if ($rule =~ /^$in(?:)mode:\s*taint\s*$/m && $rule !~ /^\s*interfile:\s*true/m) {
        $rule =~ s/^(${in}options:)[ ]*\n([ ]+)/$1\n$2interfile: true\n$2/m
          or $rule =~ s/^(${in}mode:\s*taint)[ ]*$/$1\n${in}options:\n$in  interfile: true/m;
      }
      $rule }gemsx'
  mv "$part/rules" "$crossing"
fi

caliper=$store/caliper-build
(cd "$here" && go build -o "$caliper" ./cmd/caliper)
[ -n "$out" ] || out=$store/runs/$(date +%Y-%m-%d_%H-%M-%S)
mkdir -p "$out"
out=$(cd "$out" && pwd)
work=$out/work.tsv
if [ ! -s "$work" ]; then
  "$caliper" grade --lay "$out/cases" --fetched "$store" --reviews "$reviews" $open "$@" > "$work.part"
  mv "$work.part" "$work"
fi
touch "$out/bill.tsv"

# scan NAME CASE FLAG... keeps what the scanner found, or why there is nothing.
scan() {
  local name=$1 case=$out/cases/$2 seconds
  shift 2
  [ ! -s "$case/$name.sarif" ] || return 0
  rm -f "$case/$name.failed"
  seconds=$(left)
  if [ "$seconds" -le 0 ]; then
    echo "$timed_out" > "$case/$name.failed"
    return
  fi
  if (cd "$case/tree" && within "$seconds" "$scanner" scan --sarif --no-git-ignore --jobs 4 "$@" . > "$case/$name.part" 2> "$case/$name.log"); then
    mv "$case/$name.part" "$case/$name.sarif"
  elif [ "$(left)" -le 0 ]; then
    echo "$timed_out" > "$case/$name.failed"
  else
    echo "the scanner failed: $(tail -n 1 "$case/$name.log")" > "$case/$name.failed"
  fi
}

# room waits until fewer than that many of the jobs started here still run.
room() {
  while [ "$(jobs -rp | wc -l)" -ge "$1" ]; do sleep 0.2; done
}

# Cases that look at different parts of the same code share one scan of it.
: > "$out/trees.tsv"
while IFS=$'\t' read -r id language _ _; do
  sum=$(cd "$out/cases/$id/tree" && find . -type f -print0 | LC_ALL=C sort -z | xargs -0 shasum | shasum)
  first=$(awk -F'\t' -v s="$language ${sum%% *}" '$1 == s { print $2; exit }' "$out/trees.tsv")
  printf '%s\t%s\t%s\n' "$language ${sum%% *}" "$id" "${first:-$id}" >> "$out/trees.tsv"
done < "$work"

echo "scanning $(grep -c . "$work") cases" >&2
abreast=$(($(getconf _NPROCESSORS_ONLN) / 4))
[ "$abreast" -ge 1 ] || abreast=1
# scan_all NAME starts that scan of each distinct tree.
scan_all() {
  local key id first language folders from f with
  while IFS=$'\t' read -r key id first; do
    [ "$id" = "$first" ] || continue
    language=${key% *}
    case $language in
      typescript) folders="typescript javascript" ;;
      *) folders=$language ;;
    esac
    with=() from=$shipped
    if [ "$1" != opengrep ]; then
      with=(--enable-interfile --interfile-timeout "$crossing_seconds") from=$crossing
    fi
    if [ "$1" = own-rules ]; then
      with+=(-c "$rules")
    else
      for f in $folders generic problem-based-packs; do
        with+=(-c "$from/$f")
      done
    fi
    room "$abreast"
    scan "$1" "$id" "${with[@]}" < /dev/null &
  done < "$out/trees.tsv"
}

# The engine searches across files anew for each rule, so on a large tree that
# scan takes many times as long as the plain one. It goes last, and gives a
# rule this many seconds. The score counts the times it gave one up.
crossing_seconds=20
scans() {
  scan_all opengrep
  [ -z "$rules" ] || scan_all own-rules
  scan_all opengrep-cross
  wait
  while IFS=$'\t' read -r _ id first; do
    [ "$id" != "$first" ] || continue
    for name in opengrep opengrep-cross own-rules; do
      rm -f "$out/cases/$id/$name.sarif" "$out/cases/$id/$name.failed"
      for ending in sarif failed; do
        [ ! -e "$out/cases/$first/$name.$ending" ] || cp "$out/cases/$first/$name.$ending" "$out/cases/$id/"
      done
    done
  done < "$out/trees.tsv"
}
# The reviewer mostly waits for its model, so it reads while the scanner scans.
scans &
scanning=$!

# What the reviewer answers, and the same as SARIF, which every checker writes.
answer='{"type":"object","required":["findings"],"properties":{"findings":{"type":"array","items":{"type":"object",
  "required":["file","first_line","last_line","cwe","says","path"],"properties":{"file":{"type":"string"},
  "first_line":{"type":"integer"},"last_line":{"type":"integer"},"cwe":{"type":"array","items":{"type":"integer"}},
  "says":{"type":"string"},"path":{"type":"array","items":{"type":"object","required":["file","line"],
  "properties":{"file":{"type":"string"},"line":{"type":"integer"}}}}}}}}}'
sarif='def at($f; $a; $b): {physicalLocation: {artifactLocation: {uri: ($f | ltrimstr($root + "/"))}, region: {startLine: $a, endLine: $b}}};
  {version: "2.1.0", runs: [{tool: {driver: {name: "reviewer", rules: []}}, results: [.structured_output.findings[] |
    {ruleId: "review", message: {text: .says}, properties: {tags: [.cwe[] | "CWE-\(.)"]},
     locations: [at(.file; .first_line; .last_line)],
     codeFlows: [{threadFlows: [{locations: [.path[] | {location: at(.file; .line; .line)}]}]}]}]}]}'
model=${KNOWN_FLAWS_MODEL:-claude-opus-5-6}
reviewer=${CLAUDE:-claude}

# review CASE SCOPE DOLLARS asks for a plain review, with no method: read and
# search the tree, and nothing else. dontAsk refuses what lies outside it, such
# as the answers. --restricted would too, and would skip the settings file that
# may hold the sign-in.
review() {
  local case=$out/cases/$1 prompt start
  prompt=$(sed "s|SCOPE|${2// /, }|" "$here/known-flaws/review.md")
  start=$(date +%s)
  (cd "$case/tree" && within "$(left)" "$reviewer" -p "$prompt" --model "$model" --safe-mode --strict-mcp-config --permission-mode dontAsk \
    --no-session-persistence --tools Read,Grep,Glob --max-budget-usd "$3" --output-format json --json-schema "$answer" \
    < /dev/null > "$case/reviewer.json" 2> "$case/reviewer.log") || true
  # What it cost counts, whatever came of it. With no bill, its whole share does.
  printf '%s\t%s\t%s\n' "$1" "$(($(date +%s) - start))" \
    "$(jq -e '.total_cost_usd' "$case/reviewer.json" 2>/dev/null || echo "$3")" > "$case/reviewer.bill"
  if jq -e '.structured_output.findings' "$case/reviewer.json" > /dev/null 2>&1; then
    jq --arg root "$(cd "$case/tree" && pwd -P)" "$sarif" "$case/reviewer.json" > "$case/reviewer.sarif"
  elif [ "$(left)" -le 0 ]; then
    echo "$timed_out" > "$case/reviewer.failed"
  else
    jq -er 'if .subtype == "error_max_budget_usd" then "it reached its share of the cap on money"
      else "the reviewer failed: \(.result // .subtype)" end' "$case/reviewer.json" > "$case/reviewer.failed" 2>/dev/null \
      || echo "the reviewer said nothing: $(tail -n 1 "$case/reviewer.log")" > "$case/reviewer.failed"
  fi
}

spent=0
waiting=()
while IFS=$'\t' read -r id _ who scope; do
  rm -f "$out/cases/$id/reviewer.failed"
  if [ "$who" = review ] && [ ! -s "$out/cases/$id/reviewer.sarif" ]; then
    waiting+=("$id"$'\t'"$scope")
  fi
done < "$work"
abreast=3
i=0
[ "$dollars" != 0 ] || i=${#waiting[@]}
while [ "$i" -lt "${#waiting[@]}" ]; do
  # Each gets an even share of what is left, so the cap holds whatever they do.
  share=$(awk -v d="$dollars" -v s="$spent" -v n="$((${#waiting[@]} - i))" 'BEGIN { printf "%.2f", (d - s) / n }')
  group=("${waiting[@]:i:abreast}")
  i=$((i + abreast)) reading=()
  for each in "${group[@]}"; do
    id=${each%%$'\t'*}
    if [ "$(left)" -le 0 ]; then
      echo "$timed_out" > "$out/cases/$id/reviewer.failed"
    elif awk -v s="$share" 'BEGIN { exit !(s < 0.05) }'; then
      echo "the run reached its cap on money" > "$out/cases/$id/reviewer.failed"
    else
      echo "reviewing $id, for at most \$$share" >&2
      review "$id" "${each#*$'\t'}" "$share" &
      reading+=($!)
    fi
  done
  [ "${#reading[@]}" -eq 0 ] || wait "${reading[@]}"
  for each in "${group[@]}"; do
    bill=$out/cases/${each%%$'\t'*}/reviewer.bill
    [ -s "$bill" ] || continue
    spent=$(awk -v s="$spent" '{ printf "%.4f", s + $3 }' "$bill")
    cat "$bill" >> "$out/bill.tsv"
    rm -f "$bill"
  done
done

wait "$scanning"

"$caliper" grade --score "$out/cases" --fetched "$store" $open "$@" | tee "$out/report.txt"
printf '\nThis run took %d of its %s minutes, and the reviewer cost $%.2f of its $%s. It is kept in %s\n' \
  "$((($(date +%s) - began + 59) / 60))" "$minutes" "$spent" "$dollars" "$out" | tee -a "$out/report.txt"
