---
name: security-review
description: Review a system's code for security flaws with an AI reviewer that proves each one, and keep what it found with Caliper. Use when someone asks for a security review, a vulnerability or exploit hunt, or what an attacker could do here; when a schedule calls for one; when a change touches where requests enter (a route, a handler, a controller, a web hook, a queue consumer, sign-in, or a permission check); when `caliper check` says code that requests reach has changed since it was reviewed; and when asked which parts were reviewed, when, and what is unsure.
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

## Report

- Give each finding's place, what an attacker gains, and its path. Link the
  lines.
- List what is unsure apart, with what someone must find out.
- Say which parts were not read.
- This is a model's word. It stops no change, and no law can make it. Never
  call a system secure because nothing was found.
- Never quote a secret. Say where it sits, and that it must be replaced.

To fix one, fix the cause at the place it names, commit, and run it again with
`--due`.
