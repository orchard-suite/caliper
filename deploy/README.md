# Use the numbers in an estate

`caliper push` sends numbers to an Orrery catalog. These files put them to
use: a request when a number goes past its budget, a report, and facts for the
estate's checks. Take the ones you want. Each names `github/acme/shop`,
`ada@example.com`, and `example.com`: change them to your own.

| File | Goes to |
| --- | --- |
| [orrery/requests.yaml](orrery/requests.yaml) | Orrery, as a catalog file |
| [orrery/report.yaml](orrery/report.yaml) | Orrery, as saved queries and a report |
| [trellis/structure.yaml](trellis/structure.yaml) | Trellis, as an include of its `orrery` source |

## 1. Make the source

On Orrery's Sources page, add a source of class `pusher`, registered for the
blueprints `sw_repository` and `caliper_law`. Issue it a token. Another source
makes the repositories: Caliper only adds to the ones that are there.

## 2. Push after each landing

Give the pipeline the token as `ORRERY_TOKEN` and the hub's machine address as
`ORRERY_URL`. The [job is in the README](../README.md#push-the-numbers-to-the-catalog).
The first push adds the fields and the blueprint.

## 3. Start the requests

This needs an Orrery that sends the event `orrery.light.moved`, and a Vantage
space with a kind of request.

1. In Vantage, make an automation token for that one space, with the role
   author.
2. In Orrery, save it as the secret `vantage_requests`, and name your Vantage
   address as the one origin it may be sent to.
3. In `orrery/requests.yaml`, change `as`, `grants.values`, `url`, and `kind`,
   in all three actions. The person in `as` must have signed in to Orrery and
   may see the repository. Then bring the file in with your other catalog
   files.

## 4. Set the budgets

On the repository's page in Orrery, fill in the budget of each number you care
about: `structure_change_spread_budget`, `structure_old_breaks_budget`, and
`structure_hidden_ties_budget`. A number with no budget starts nothing.

One crossing files one request. Only a move from one light to another is a
crossing. So a budget set below where the number already stands starts
nothing, and neither does a first reading that is already past its budget.

## 5. Make the report

Save the queries, put their ids in the layout, and make the report. `ORRERY` is
the hub's machine address. `TOKEN` is a personal key of whoever will own the
report, made under their name, Your agents. It takes `curl`, `jq`, and `yq` 4.

```sh
(
  set -eo pipefail
  api() { curl -fsS -H "authorization: Bearer $TOKEN" -H 'content-type: application/json' "$@"; }
  report=$(yq -o json '.' deploy/orrery/report.yaml)
  for name in $(jq -r '.queries | keys[]' <<<"$report"); do
    id=$(jq ".queries.$name" <<<"$report" | api "$ORRERY/v1/queries" -d @- | jq -r .id)
    report=$(jq --arg was "{ query: $name }" --arg now "{ query: $id }" \
      '.report.layout |= (split($was) | join($now))' <<<"$report")
  done
  jq '{inputs: .report}' <<<"$report" | api "$ORRERY/v1/actions/orrery_report_new/run" -d @-
)
```

Run it once: a second run makes them all again. On the report's page, publish
the first edition and set a weekly schedule. A change since the last edition
shows from the second one on.

To show it on a space's Overview in Vantage, its owner adds the widget
`report` with the report's key, the last part of its address in Orrery:

```yaml
- { kind: report, size: m, ref: structure-of-shop }
```

It shows the headline numbers of the newest editions. Vantage must be set up
to read this Orrery (`CATALOG_ASK`), and each person sees only what they may
read there.

## 6. Give Trellis the facts

Put `trellis/structure.yaml` beside your Trellis config, and include it on the
`orrery` source, after `standard`:

```yaml
include: [standard, caliper/structure.yaml]
```

Rules can then read each law (`structure_law`), each part that breaks one
(`structure_part`), and the numbers (`structure` on `repository`). To count a
checker's findings as open alerts of the repository, name the checker on the
one line the file marks. It is off until you do.

A checker you name that ran and found nothing counts as zero. One that never ran
adds nothing, so a repository that neither it nor the forge has looked at says
no data.
