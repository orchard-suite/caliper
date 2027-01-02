#!/usr/bin/env python3
"""Scan a commit's code for security flaws with Opengrep, by a set of rules.

  scan.py rules          fetch the open rules, for a scan that will have no way out
  scan.py findings DIR   write what HEAD's tree holds to DIR/opengrep.sarif

Caliper runs no scanner and ships no rule, so this script does the one and
fetches the other. It runs in the repository it scans. Three sets of rules run:

- The open rules, at the one commit the settings pin. They are fetched, never
  shipped: their license forbids selling them on.
- An organization's own, in the folder `rules/` beside its settings.
- The repository's own, in its `laws/scan/`.

SCAN_CONFIG names the folder that holds the settings, `config.json`, and the
rules beside them. Left out, the settings are scan.json beside this script.
SCAN_CACHE is where the open rules and what was found are kept, and OPENGREP
names the scanner.

What the code says cannot quiet it. Ignore files and `nosemgrep` comments in a
repository count for nothing.
"""

from __future__ import annotations

import fnmatch
import hashlib
import json
import os
import re
import shutil
import sqlite3
import subprocess
import sys
import tempfile
import time

HERE = os.path.dirname(os.path.realpath(__file__))
CONFIG = os.path.abspath(os.environ["SCAN_CONFIG"]) if os.environ.get("SCAN_CONFIG") else ""
CACHE = os.environ.get("SCAN_CACHE") or os.path.expanduser("~/.cache/caliper/scan")
OWN = "laws/scan"  # a repository's own rules, beside its laws
FORMAT = "2"  # a change to what a cached row means


class Stop(Exception):
    """What stops the scan. Nothing was found out."""


def git(*args: str, cwd: str | None = None, data: bytes | None = None) -> bytes:
    done = subprocess.run(["git", *args], cwd=cwd, input=data, capture_output=True)
    if done.returncode:
        raise Stop(f"git {args[0]}: {done.stderr.decode(errors='replace').strip()}")
    return done.stdout


def text(*args: str) -> str:
    return git(*args).decode().strip()


# ---- the rules -------------------------------------------------------------

def config() -> dict:
    at = os.path.join(CONFIG, "config.json") if CONFIG else os.path.join(HERE, "scan.json")
    try:
        with open(at, encoding="utf-8") as f:
            return json.load(f)
    except (OSError, ValueError) as why:
        raise Stop(f"the settings do not read: {why}") from None


def open_rules(cfg: dict) -> str:
    """The open rules at the pinned commit, fetched once. Git checks the bytes."""
    at = os.path.join(CACHE, "open-" + cfg["open"]["commit"])
    if os.path.isdir(at):
        return at
    os.makedirs(CACHE, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=CACHE) as tmp:
        git("init", "-q", tmp)
        try:
            git("fetch", "-q", "--depth", "1", cfg["open"]["from"], cfg["open"]["commit"], cwd=tmp)
        except Stop as why:
            raise Stop(f"the open rules are not in {CACHE}, and could not be fetched. Run `rules` once where there is a way out. {why}") from None
        tree = os.path.join(tmp, "tree")
        os.mkdir(tree)
        tar = git("archive", "FETCH_HEAD", cwd=tmp)
        subprocess.run(["tar", "-x", "-C", tree], input=tar, check=True)
        try:
            os.rename(tree, at)
        except OSError:  # another scan put it there first
            if not os.path.isdir(at):
                raise
    return at


def is_rule(name: str) -> bool:
    return name.endswith((".yaml", ".yml")) and not name.endswith((".test.yaml", ".test.yml", ".fixed.yaml"))


def digest(*parts: str | bytes) -> str:
    h = hashlib.sha256()
    for p in parts:
        b = p.encode() if isinstance(p, str) else p
        h.update(len(b).to_bytes(8, "big") + b)
    return h.hexdigest()


class Rules:
    """One set of rules: a folder laid out in the work folder under `name`.

    A rule is named for the folder it sits in, so the folder's name is the same
    in every scan and on every machine.
    """

    def __init__(self, name: str, files: dict[str, bytes], across: bool = False, handles=None):
        self.name, self.files, self.across, self.handles = name, files, across, handles
        self.digest = digest(name, str(across), *[x for k in sorted(files) for x in (k, files[k])])

    def lay(self, work: str) -> str:
        at = os.path.join(work, self.name)
        if not os.path.isdir(at):
            for rel, body in self.files.items():
                to = os.path.join(at, rel)
                os.makedirs(os.path.dirname(to), exist_ok=True)
                with open(to, "wb") as f:
                    f.write(body)
        return at


def folder(at: str) -> dict[str, bytes]:
    out = {}
    for base, _, names in os.walk(at):
        for n in names:
            if is_rule(n):
                p = os.path.join(base, n)
                with open(p, "rb") as f:
                    out[os.path.relpath(p, at)] = f.read()
    return out


def split(name: str, files: dict[str, bytes]) -> list[Rules]:
    """Rules under `across/` follow data from file to file, so they read the
    whole tree each time. The rest read one file alone, and are cached."""
    one = {k: v for k, v in files.items() if not k.startswith("across/")}
    many = {k: v for k, v in files.items() if k.startswith("across/")}
    return [Rules(n, f, a) for n, f, a in ((name, one, False), (name + "-across", many, True)) if f]


def house_rules(cfg: dict) -> list[Rules]:
    root = open_rules(cfg)
    sets = []
    for lang, globs in cfg["languages"].items():
        files = {}
        for d in cfg["open"]["folders"].get(lang, []):
            for rel, body in folder(os.path.join(root, d)).items():
                files[os.path.join(d, rel)] = body
        if files:
            sets.append(Rules(f"open-{lang}", files, handles=globs))
    if CONFIG:
        sets += split("house", folder(os.path.join(CONFIG, "rules")))
    return sets


def own_rules(tree: "Tree") -> list[Rules]:
    return split("own", tree.under(OWN))


# ---- the trees -------------------------------------------------------------

class Tree:
    """The files of one commit: path to blob."""

    def __init__(self, files: dict[str, str]):
        self.files = files

    @classmethod
    def of(cls, commit: str) -> "Tree":
        files = {}
        for row in git("ls-tree", "-r", "-z", commit).split(b"\0"):
            if row:
                meta, path = row.split(b"\t", 1)
                mode, _, sha = meta.split()
                if mode in (b"100644", b"100755"):
                    files[os.fsdecode(path)] = sha.decode()
        return cls(files)

    def read(self, shas: list[str]) -> dict[str, bytes]:
        out, want = {}, list(dict.fromkeys(shas))
        if want:
            raw, at = git("cat-file", "--batch", data="\n".join(want).encode() + b"\n"), 0
            for s in want:
                end = raw.index(b"\n", at)
                size = int(raw[at:end].split()[2])
                out[s] = raw[end + 1:end + 1 + size]
                at = end + size + 2
        return out

    def under(self, prefix: str) -> dict[str, bytes]:
        names = {p: s for p, s in self.files.items() if p.startswith(prefix + "/") and is_rule(p)}
        held = self.read(list(names.values()))
        return {p[len(prefix) + 1:]: held[s] for p, s in names.items()}


def matches(path: str, globs: list[str]) -> bool:
    """A glob with a slash is for the whole path, and one without for any one
    folder or file name in it."""
    names = path.split("/")
    return any(fnmatch.fnmatchcase(path, g) if "/" in g else any(fnmatch.fnmatchcase(n, g) for n in names) for g in globs)


SHEBANG = ((r"python", ".py"), (r"\b(ba|z|da|k)?sh\b", ".sh"), (r"\b(node|bun|deno)\b", ".js"))


def told(path: str, first: bytes | None) -> str:
    """The name the scanner is shown. It tells a language by a file's ending, so
    a command with none, and a Dockerfile with a second name, are given one."""
    name = path.rsplit("/", 1)[-1]
    if name.startswith("Dockerfile."):
        return path + ".dockerfile"
    if first and first.startswith(b"#!"):
        line = first.split(b"\n", 1)[0].decode(errors="replace")
        for what, ending in SHEBANG:
            if re.search(what, line):
                return path + ending
    return path


# ---- the scan --------------------------------------------------------------

class Scanner:
    def __init__(self, cfg: dict):
        self.cfg = cfg
        self.program = shutil.which(os.environ.get("OPENGREP") or "opengrep")
        if not self.program:
            raise Stop("Opengrep is not here. Install it, or name it in OPENGREP")
        self.version = subprocess.run([self.program, "--version"], capture_output=True, text=True).stdout.strip()
        os.makedirs(CACHE, exist_ok=True)
        self.db = sqlite3.connect(os.path.join(CACHE, "found.db"), timeout=60)
        self.db.execute("pragma journal_mode=wal")
        self.db.execute("create table if not exists found (key text primary key, day integer, rows text) without rowid")
        self.today = int(time.time() // 86400)
        self.db.execute("delete from found where day < ?", (self.today - 30,))
        self.db.commit()
        self.unread: set[tuple[str, str]] = set()

    def key(self, rules: Rules, *what: str) -> str:
        return digest(FORMAT, self.version, rules.digest, json.dumps(self.cfg["off"], sort_keys=True), *what)

    def held(self, keys: list[str]) -> dict[str, list]:
        out = {}
        for i in range(0, len(keys), 500):
            part = keys[i:i + 500]
            marks = ",".join("?" * len(part))
            for k, rows in self.db.execute(f"select key, rows from found where key in ({marks})", part):
                out[k] = json.loads(rows)
            self.db.execute(f"update found set day = ? where day <> ? and key in ({marks})", (self.today, self.today, *part))
        self.db.commit()
        return out

    def keep(self, rows: dict[str, list]) -> None:
        self.db.executemany("insert or replace into found values (?, ?, ?)", [(k, self.today, json.dumps(v)) for k, v in rows.items()])
        self.db.commit()

    def scan(self, tree: Tree, sets: list[Rules]) -> list[dict]:
        """What the rules find."""
        wanted = {p: s for p, s in tree.files.items() if not matches(p, self.cfg["skip"])}
        bare = tree.read([s for p, s in wanted.items() if "." not in p.rsplit("/", 1)[-1]])
        names = {p: told(p, bare.get(s)) for p, s in wanted.items()}
        out: list[dict] = []
        for rules in sets:
            files = {p: s for p, s in wanted.items() if not rules.handles or matches(names[p], rules.handles)}
            if not files:
                continue
            if rules.across:
                key = self.key(rules, *[x for p in sorted(files) for x in (p, files[p])])
                held = self.held([key])
                if key not in held:
                    rows, unread = self.run(tree, rules, files, names)
                    held = {key: [r for p in sorted(rows) for r in rows[p]]}
                    if not unread:
                        self.keep(held)
                out += held[key]
                continue
            keys = {p: self.key(rules, p, s) for p, s in files.items()}
            held = self.held(list(keys.values()))
            miss = {p: files[p] for p in files if keys[p] not in held}
            if miss:
                rows, unread = self.run(tree, rules, miss, names)
                fresh = {keys[p]: rows.get(p, []) for p in miss}
                held |= fresh
                # A file a rule gave up on is not kept, so the next scan tries again.
                self.keep({keys[p]: fresh[keys[p]] for p in miss if p not in unread})
            for p in files:
                out += held[keys[p]]
        return sorted(out, key=lambda r: (r["path"], r["line"], r["rule"]))

    def run(self, tree: Tree, rules: Rules, files: dict[str, str], names: dict[str, str]) -> tuple[dict[str, list], set[str]]:
        """Scan these files, laid out alone in a folder of their own."""
        with tempfile.TemporaryDirectory(prefix="scan-") as work:
            at = rules.lay(work)
            held = tree.read(list(files.values()))
            top = os.path.join(work, "tree")
            for p, s in files.items():
                to = os.path.join(top, names[p])
                os.makedirs(os.path.dirname(to), exist_ok=True)
                with open(to, "wb") as f:
                    f.write(held[s])
            limit = self.cfg["seconds_a_rule"]
            found, unread = self.ask(top, at, rules, ["."], limit)
            if unread and not rules.across:  # a busy machine: once more, alone and with more time
                again, unread = self.ask(top, at, rules, sorted(unread), limit * 4)
                found.update(again)
            real = {names[p]: p for p in files}
            found = {real[n]: [{**row, "path": real[n]} for row in rows] for n, rows in found.items()}
            unread = {real[n] for n in unread}
        self.unread |= {(p, rules.name) for p in unread}
        return found, unread

    def ask(self, top: str, at: str, rules: Rules, targets: list[str], limit: int) -> tuple[dict[str, list], set[str]]:
        args = [self.program, "scan", "--json", "--quiet",
                "--disable-nosem", "--x-ignore-semgrepignore-files", "--no-git-ignore",
                "--jobs", str(max(1, min(4, (os.cpu_count() or 2) // 2))),
                "--timeout", str(limit), "--timeout-threshold", "0",
                "--max-target-bytes", str(self.cfg["largest_file"]), "--config", "../" + os.path.basename(at)]
        if rules.across:
            args.append("--enable-interfile")
        done = subprocess.run([*args, "--", *targets], cwd=top, capture_output=True, text=True)
        try:
            said = json.loads(done.stdout)
        except ValueError:
            raise Stop(f"opengrep exited {done.returncode} and left no answer: {done.stderr.strip()[-800:]}") from None
        if done.returncode not in (0, 1):
            why = "; ".join(str(e.get("message", ""))[:300] for e in said.get("errors", [])[:3])
            raise Stop(f"opengrep exited {done.returncode}: {why or done.stderr.strip()[-800:]}")
        unread = set()
        for e in said.get("errors", []):
            kind = json.dumps(e.get("type", ""))
            if re.search("Timeout|OutOfMemory|StackOverflow|TooManyMatches", kind) and e.get("path"):
                unread.add(os.path.normpath(e["path"]))
            elif e.get("level") == "error" and not e.get("path"):
                raise Stop(f"opengrep could not run a rule: {str(e.get('message', ''))[:400]}")
        rows: dict[str, list] = {}
        seen = set()
        for r in said["results"]:
            extra = r["extra"]
            rule = r["check_id"]
            if rules.name.startswith("open-"):
                rule = "open." + rule[len(rules.name) + 1:]
                if (extra.get("metadata") or {}).get("category") != "security":
                    continue
            if matches(rule, self.cfg["off"]):
                continue
            p = os.path.normpath(r["path"])
            spot = (rule, p, r["start"]["offset"], r["end"]["offset"])
            if spot in seen:
                continue
            seen.add(spot)
            rows.setdefault(p, []).append({"rule": rule, "path": p, "line": r["start"]["line"],
                                           "says": " ".join(extra["message"].split())})
        return rows, unread


def sarif(rows: list[dict], version: str, at: str) -> None:
    """The standard findings file, under the scanner's own name."""
    rules = sorted({r["rule"] for r in rows})
    with open(at, "w", encoding="utf-8") as f:
        json.dump({"$schema": "https://json.schemastore.org/sarif-2.1.0.json", "version": "2.1.0", "runs": [{
            "tool": {"driver": {"name": "Opengrep", "version": version, "rules": [{"id": r} for r in rules]}},
            "invocations": [{"executionSuccessful": True}],
            "results": [{"ruleId": r["rule"], "level": "error", "message": {"text": r["says"]},
                         "locations": [{"physicalLocation": {"artifactLocation": {"uri": quoted(r["path"])},
                                                             "region": {"startLine": r["line"]}}}]} for r in rows],
        }]}, f)


def quoted(path: str) -> str:
    from urllib.parse import quote
    return quote(path)


# ---- the doors -------------------------------------------------------------

def findings(out: str) -> None:
    cfg = config()
    scanner = Scanner(cfg)
    tree = Tree.of("HEAD")
    rows = scanner.scan(tree, house_rules(cfg) + own_rules(tree))
    os.makedirs(out, exist_ok=True)
    sarif(rows, scanner.version, os.path.join(out, "opengrep.sarif"))
    for path, rules in sorted(scanner.unread):
        print(f"scan: a rule of {rules} ran out of time on {path}, so it was not read in full", file=sys.stderr)
    print(f"scan: {len(rows)} found in {len(tree.files)} files at {text('rev-parse', '--short', 'HEAD')}", file=sys.stderr)


def main(args: list[str]) -> int:
    if args in (["-h"], ["--help"]):
        print(__doc__)
        return 0
    try:
        if args == ["rules"]:
            print(open_rules(config()))
        elif len(args) == 2 and args[0] == "findings":
            out = os.path.abspath(args[1])
            os.chdir(text("rev-parse", "--show-toplevel"))
            findings(out)
        else:
            print(__doc__, file=sys.stderr)
            return 2
    except (Stop, OSError, sqlite3.Error) as why:
        print(f"scan: {why}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
