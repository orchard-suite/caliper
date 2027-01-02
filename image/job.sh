#!/usr/bin/env bash
# What the image runs: one scan of one repository, in a container with no
# special rights. The code is mounted at /code and only read: every step works
# on a copy, so a job can neither change it nor need to.
set -euo pipefail

usage() {
  cat <<'USAGE'
Usage: docker run IMAGE COMMAND

  rules                  fetch the open rules into /cache; the one step that
                         needs a way out to where the rules are kept
  scan [--push]          run the rules on the commit at /code, with no network,
                         and leave /out/findings/opengrep.sarif; --push then
                         sends the counts to the catalog, as caliper push does
  review --dollars N ... have the AI reviewer read that commit, and leave
                         /out/review.sarif; takes what review.sh takes
  caliper ...            run caliper itself on a copy of /code

Mounts:
  /code    the repository, a clone with its .git; read-only
  /out     what a job leaves, a folder for each repository; keep it, and the
           next review knows what was read and the next scan counts both
  /cache   the open rules, and what was found before
  /config  your settings, config.json, and your rules in rules/; optional
  /tmp     room to work, when the rest of the disk is read-only

The review finds its model as the claude program does, in ANTHROPIC_BASE_URL
and ANTHROPIC_AUTH_TOKEN. --push reads ORRERY_URL and ORRERY_TOKEN. The image
holds no key.
USAGE
}
fail() { echo "caliper job: $*" >&2; exit 1; }
refuse() { echo "caliper job: $*" >&2; usage >&2; exit 2; }

review=/opt/caliper/skills/security-review
export SCAN_CACHE=/cache
[ ! -f /config/config.json ] || export SCAN_CONFIG=/config
# Whoever the container runs as, its home is its own and is gone with it.
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export HOME=$work/home
mkdir "$HOME"

# The catalog's token is for the push alone: no scanner and no model's program
# is started with it.
url=${ORRERY_URL:-} token=${ORRERY_TOKEN:-}
unset ORRERY_URL ORRERY_TOKEN

# copy makes a clone that borrows what /code holds, with the commit checked out.
# It brings what landings kept, the address the clone came from, and the last
# review.
copy() {
  local from commit
  git -C /code rev-parse --git-dir > /dev/null 2>&1 || fail "/code is no git repository; mount a clone there"
  commit=$(git -C /code rev-parse --verify --quiet 'HEAD^{commit}') || fail "/code has no commit"
  git clone --quiet --shared --no-checkout /code "$work/code" 2> "$work/log" || { cat "$work/log" >&2; fail "/code does not copy"; }
  cd "$work/code"
  git fetch --quiet origin 'refs/notes/caliper*:refs/notes/caliper*'
  from=$(git -C /code config --get remote.origin.url || true)
  if [ -n "$from" ]; then git remote set-url origin "$from"; else git remote remove origin; fi
  git -c advice.detachedHead=false checkout --quiet --detach "$commit"
  if [ -s /out/review.sarif ]; then
    mkdir -p .git/caliper
    cp /out/review.sarif .git/caliper/review.sarif
  fi
}
# leave FILE NAME puts a file in /out whole, or not at all.
leave() {
  mkdir -p "$(dirname "/out/$2")"
  cp "$1" "/out/$2.part"
  mv "/out/$2.part" "/out/$2"
}
# shown passes on what caliper printed. The copy is gone in a moment, so the
# call that reads the next page names none: `caliper` here makes its own.
shown() { sed "s| --repo $work/code||"; }
writable() { [ -d /out ] && [ -w /out ] || fail "/out cannot be written; mount a folder that user $(id -u) may write"; }

[ $# -gt 0 ] || refuse "name a command"
command=$1
shift
case $command in
  rules)
    [ $# -eq 0 ] || refuse "rules takes nothing"
    "$review/scan.py" rules
    ;;
  scan)
    push=''
    if [ "${1:-}" = --push ]; then push=yes; shift; fi
    [ $# -eq 0 ] || refuse "scan knows no $1"
    [ -z "$push" ] || { [ -n "$url" ] && [ -n "$token" ]; } || fail "--push needs ORRERY_URL and ORRERY_TOKEN"
    writable
    copy
    "$review/scan.py" findings "$work/findings"
    leave "$work/findings/opengrep.sarif" findings/opengrep.sarif
    [ -z "$push" ] ||
      ORRERY_URL=$url ORRERY_TOKEN=$token CALIPER_FINDINGS=$work/findings caliper push
    ;;
  review)
    writable
    copy
    "$review/review.sh" "$@" | shown
    # Nothing is there when this only asked for help.
    [ ! -s .git/caliper/review.sarif ] || leave .git/caliper/review.sarif review.sarif
    ;;
  caliper)
    copy
    [ "${1:-}" != push ] || export ORRERY_URL=$url ORRERY_TOKEN=$token
    caliper "$@"
    ;;
  -h | --help | help) usage ;;
  *) refuse "it knows no $command" ;;
esac
