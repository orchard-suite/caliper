---
name: security-review
description: Review a system's code for security flaws with an AI reviewer that proves each one, and keep what it found with Caliper. Use when someone asks for a security review, a vulnerability or exploit hunt, or what an attacker could do here; when a schedule calls for one; when a change touches where requests enter (a route, a handler, a controller, a web hook, a queue consumer, sign-in, or a permission check); when `caliper check` says code that requests reach has changed since it was reviewed; when a security flaw was fixed, to write the scanner rule that stops its return; and when asked which parts were reviewed, when, and what is unsure.
---

# Review a system for security flaws

A model reads the code from where requests enter and claims what is wrong.
Caliper checks every step of each claim against the commit. A second model, in
a conversation of its own, tries to prove each one wrong. What is left is
found, unsure, or proved wrong, and Caliper keeps it.

Do not review in this conversation, and do not write findings of your own into
the record. You may have written the code, and nothing would check you. The
script runs both passes in fresh conversations.

## See what is known

```sh
caliper review          # found, unsure, entry points, and each part: read, or not read
caliper review --due    # the files to read again; nothing when none is due
```

This is free. A `caliper` that does not know `review` is an older one on the
path: this plugin's own is `<this folder>/../../bin/caliper`. A part that says `not read` is not clear. Say so when you report.

## Run one

A review costs money, so it takes a cap. Ask for one if nobody gave it, unless
the person's words or the schedule set it. A tiny service costs under a dollar,
and a few packages of a real system 2 to 4 dollars. It reads about as much as
its cap allows, so review a large system in parts, with `--scope`. The script is beside this file:

```sh
bash "<this folder>/review.sh" --dollars 3                    # all of it
bash "<this folder>/review.sh" --dollars 2 --due              # only what changed; free when nothing did
bash "<this folder>/review.sh" --dollars 2 --scope "internal/api internal/auth"
```

It reads the last commit, never edits that are not committed. Name another with
`--at`. It takes minutes, so run it in the background. `--sarif FILE` leaves a
copy in SARIF. `--help` lists the rest.

It needs `bash`, git, and a `claude` program that can reach a model. In a
sandbox that is the one you run in, and it needs no sign-in.

When it stops on its cap with no answer, nothing was kept. Raise the cap or
narrow `--scope`. When only the second pass stopped, every claim is kept as
unsure.

## On a change

Commit the change, then run it with `--due`. It reads the entry points that
lead to what changed, and the changed files nobody had read. The first time, it
reads everything.

## On a schedule

Who answers for the system picks how often and how much, and writes the line
into the scheduler they already have. Never pick either for them. Each run is
the same command in a clone that stays:

```text
0 5 * * 1  cd /srv/clones/acme && git pull -q && bash <this folder>/review.sh --dollars 3 --due
```

Where nobody's machine should do it, each release of Caliper has an image that
runs the same command in a container, and the scanner's rules too. Its README
says how, under "Scan in a container".

## Report

- Give each finding's place, what an attacker gains, and its path. Link the
  lines.
- List what is unsure apart, with what someone must find out.
- Say which parts were not read.
- This is a model's word. It stops no change, and no law can make it. Never
  call a system secure because nothing was found.
- Never quote a secret. Say where it sits, and that it must be replaced.

## Fix one, and write its rule

Fix the cause at the place it names, and commit. Then write a rule for the
repository's own scanner, in the same piece of work. A model may not find the
flaw twice, and a rule finds what it says every time. This costs nothing.

1. Take the finding's `name` from `caliper review`. Do this for each finding you
   fixed, and for each one that says `rule: none yet`. A finding you just fixed
   reads as unsure, since its code changed. It stays so until the next review
   reads the code again and calls it fixed. The rule does not wait for that.
2. Find the folder of rules that the repository's own check has its scanner
   read, such as `rules/`. Write the rule there, in a file named for the flaw's
   shape. With no scanner yet, `caliper checkers` names the free ones and how
   to add one.
3. Say the shape of the flaw, not its one line: any value of a request that
   reaches the text of a query, or every handler that reads an order without
   asking who calls. Name no variable that the next author would name
   otherwise. Name the finding in the rule. This one is for Opengrep:

   ```yaml
   rules:
     - id: request-in-query-text
       mode: taint
       languages: [go]
       severity: ERROR
       message: A request's value is joined into the text of a query. Pass it as an argument.
       metadata: { category: security, cwe: ["CWE-89"], finding: CWE-89-1a2b3c4d5e6f }
       options: { interfile: true }
       pattern-sources:
         - pattern: "($R : *http.Request)"
       pattern-sinks:
         - patterns:
             - pattern-either:
                 - pattern: $DB.Query($TEXT, ...)
                 - pattern: $DB.QueryRow($TEXT, ...)
                 - pattern: $DB.Exec($TEXT, ...)
             - focus-metavariable: $TEXT
   ```

   Opengrep follows a value into another file only with `interfile: true` in the
   rule and `--enable-interfile` on the command line, and even then it loses
   some calls.
4. Prove it, with the commit that fixed the flaw:

   ```sh
   bash "<this folder>/rule.sh" --finding CWE-89-1a2b3c4d5e6f --fix HEAD rules/request-in-query-text.yaml
   ```

   It runs the scanner on the commit before the fix and on the fix. It refuses a
   rule that misses the flaw or still finds something, and says what. Mend the
   rule and run it again. When what it still finds is the same flaw in another
   place, fix that too, and name the commit before the first fix with
   `--before`. `--help` lists the rest: another scanner, and a flaw that someone
   else found.
5. That proves the rule on one flaw only. Outside the repository, write the flaw
   the two or three other ways the next author might, such as in another handler,
   in another file, or with a format call, and one safe way beside them. Scan
   those with the rule. Widen it where it misses one, and prove it again. Say in
   the rule what it cannot see.
6. When `rule.sh` says no law holds the scanner, nothing stops the flaw's return
   yet. Add the law it names, whose `from` is an `escape`: the finding. Where
   laws need their owner's yes, ask for it.
7. Commit the rule, and run the repository's own check. Then bring the flaw back
   in a scratch clone and run that check there. It must stop, and name the rule.
   When it passes, its scan does not read the rule.

Some flaws no rule can say, such as a limit nobody set. Never bend a rule until
it only matches the old text. Say that no rule holds it, so the reviewer is
what watches for it.
