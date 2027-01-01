#!/usr/bin/env bash
# Proves a scanner rule on a security flaw that was fixed: runs the scanner with
# that rule alone on the commit before the fix and on the fix, and has Caliper
# refuse a rule that does not find the flaw in the first and nothing in the
# second. Caliper itself runs no scanner, so this script does. It calls no model
# and costs nothing. It must run with the bash of macOS, which is 3.2.
set -euo pipefail

usage() {
  cat <<'USAGE'
Usage: rule.sh --finding NAME [flags] RULE

RULE is the rule's file, in the repository whose scanner will read it.

  --finding NAME      the finding it came from, as caliper review names it
  --fix REV           the commit that fixed it (HEAD)
  --before REV        the commit before the fix (the fix's first parent)
  --place FILE:LINES  for a flaw the reviewer did not find: where it was before
                      the fix, such as store/store.go:5-9. NAME is then any name
                      it goes by, such as an incident's
  --shared            the rule is kept in another repository, whose rules this
                      one's scanner reads too
  --scan COMMAND      how to run another scanner. It starts at the top of a
                      clean tree, finds the rule's path in $RULE, writes SARIF
                      to standard output, and exits 0 whatever it finds
                      (Opengrep, which follows data across files)
  --repo DIR          the repository (the folder you are in)

CALIPER names the caliper to ask, and OPENGREP the scanner.
USAGE
}
fail() { echo "security-review: $*" >&2; exit 1; }
refuse() { echo "security-review: $*" >&2; usage >&2; exit 2; }

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
finding='' fix=HEAD before='' place='' shared='' scan='' repo=. rule=''
while [ $# -gt 0 ]; do
  case $1 in
    --shared) shared=yes; shift; continue ;;
    -h | --help) usage; exit 0 ;;
    --finding | --fix | --before | --place | --scan | --repo)
      [ $# -ge 2 ] && [ -n "$2" ] || refuse "$1 takes a value" ;;
    -*) refuse "it knows no $1" ;;
    *) [ -z "$rule" ] || refuse "$1 is one file too many"; rule=$1; shift; continue ;;
  esac
  case $1 in
    --finding) finding=$2 ;;
    --fix) fix=$2 ;;
    --before) before=$2 ;;
    --place) place=$2 ;;
    --scan) scan=$2 ;;
    --repo) repo=$2 ;;
  esac
  shift 2
done
[ -n "$finding" ] && [ -n "$rule" ] || refuse "name the finding with --finding, and the rule's file"
[ -f "$rule" ] || fail "there is no file $rule"
rule=$(cd "$(dirname "$rule")" && pwd -P)/$(basename "$rule")

caliper=${CALIPER:-$here/../../bin/caliper}
command -v "$caliper" > /dev/null || fail "there is no caliper at $caliper"
export OPENGREP=${OPENGREP:-opengrep}
if [ -z "$scan" ]; then
  command -v "$OPENGREP" > /dev/null || fail "Opengrep is not here. Install it, name it in OPENGREP, or name another scanner with --scan"
  scan='"$OPENGREP" scan --quiet --enable-interfile --config "$RULE" --sarif .'
fi

# A path as the programs of this system write it.
native() { if command -v cygpath > /dev/null; then cygpath -m "$1"; else printf '%s' "$1"; fi; }
top=$(git -C "$repo" rev-parse --show-toplevel) || fail "$repo is no git repository"
fixed=$(git -C "$top" rev-parse --verify --quiet "$fix^{commit}") || fail "$fix names no commit here"
was=$(git -C "$top" rev-parse --verify --quiet "${before:-$fixed^}^{commit}") || fail "${before:-the commit before $fix} names no commit here"

temp=$(mktemp -d)
clean() {
  for tree in before fix; do
    git -C "$top" worktree remove --force "$temp/$tree" > /dev/null 2>&1 || true
  done
  rm -rf "$temp"
}
trap clean EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
# The scanner gets a copy, so the rule is the same one on both commits, and its
# own file is none of the code it reads.
mkdir "$temp/rule"
cp "$rule" "$temp/rule/"
RULE=$(native "$temp/rule/$(basename "$rule")")
export RULE
git -C "$top" -c core.hooksPath=/dev/null worktree add --quiet --detach "$temp/before" "$was"
git -C "$top" -c core.hooksPath=/dev/null worktree add --quiet --detach "$temp/fix" "$fixed"
# What the fix tells the scanner to pass over is passed over before it too. A
# flaw that is only hidden then is not found there, and the rule is refused.
ignores() { git -C "$1" ls-files -z -- .semgrepignore '**/.semgrepignore'; }
ignores "$temp/before" | while IFS= read -r -d '' file; do rm -f "$temp/before/$file"; done
ignores "$temp/fix" | while IFS= read -r -d '' file; do
  mkdir -p "$temp/before/$(dirname "$file")"
  cp "$temp/fix/$file" "$temp/before/$file"
done

# scan_tree NAME runs the scanner on one of the two trees.
scan_tree() {
  (cd "$temp/$1" && bash -c "$scan") > "$temp/$1.sarif" 2> "$temp/$1.log" && return
  tail -n 20 "$temp/$1.log" >&2
  fail "the scanner failed on $1, so the rule is not proved"
}
scan_tree before &
first=$!
scan_tree fix &
second=$!
ran=yes
wait "$first" || ran=''
wait "$second" || ran=''
[ -n "$ran" ] || exit 1

set -- --repo "$(native "$top")" --finding "$finding" --before "$was" --fix "$fixed" \
  --before-findings "$(native "$temp/before.sarif")" --fix-findings "$(native "$temp/fix.sarif")"
[ -z "$place" ] || set -- "$@" --place "$place"
[ -z "$shared" ] || set -- "$@" --shared
"$caliper" rule "$@" -- "$(native "$rule")"
