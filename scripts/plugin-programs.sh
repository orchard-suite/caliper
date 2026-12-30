#!/bin/sh
# Puts a release's built programs where the plugin's launcher looks for them:
#   scripts/plugin-programs.sh <folder> [<plugin's bin>]
# The folder holds caliper-<os>-<arch>[.exe] and their SHA256SUMS, as a
# release publishes them. The plugin carries those files, byte for byte, and
# their sums, so what an agent runs and what a pipeline takes from the same
# release are one program.
set -eu
from=$(cd "$1" && pwd)
bin=${2:-$(cd "$(dirname "$0")/.." && pwd)/bin}

sums() { if command -v sha256sum >/dev/null; then sha256sum "$@"; else shasum -a 256 "$@"; fi; }
(cd "$from" && sums -c SHA256SUMS >/dev/null) || {
  echo "plugin: a program in $from is not the one SHA256SUMS names" >&2
  exit 1
}

rm -rf "$bin"/*-*/ "$bin/SHA256SUMS"
while read -r sum file; do
  file=${file#\*} # how some systems mark a binary file
  target=${file#caliper-} ext=
  case "$target" in *.exe) target=${target%.exe} ext=.exe ;; esac
  mkdir -p "$bin/$target"
  cp "$from/$file" "$bin/$target/caliper$ext"
  chmod 755 "$bin/$target/caliper$ext"
  echo "$sum  $target/caliper$ext" >> "$bin/SHA256SUMS"
done < "$from/SHA256SUMS"
