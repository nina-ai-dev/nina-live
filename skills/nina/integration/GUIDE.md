# Integration: how several agents land on main together

Several agents change Nina at once, across nina-narratives, nina-live, the plugins, metis-runtime and metis-worlds.
This guide is how their work lands without a long local test run in front of each push, and how a break between
two agents' features is found and fixed.

## Three tiers

| tier | who | what | how long |
|---|---|---|---|
| 1. unit tests | the agent who changed the code | the tests of the code it changed, and only those: `go test ./pkg/...` for the package, `pytest path/test_x.py` for the file, the card's own joint | seconds |
| 2. smoke | the controller, after a batch of pushes | nothing crashes: the images build against their goldens, her screens against the fake panel (`npm test` in nina-testing, about 20 s) | minutes |
| 3. full regression | CI | every main together: certification (`sitl/certify.sh`), nina-live build, vet and test, her screens and cards | about an hour |

Certification is part of the full regression. It runs in CI, never as a gate in front of an agent's push.

## The agent's loop

1. Change the code. Write its unit test, and a CONTROL (the test fails without the change).
2. Run that unit test and nothing more. Do not run sitl, homeloop, the generated set, certify or a whole suite.
3. Commit, then `git fetch && git rebase origin/main`, then push to main. If the push is rejected, rebase again and
   push. Agents push in parallel; whoever comes second rebases.
4. A one-line note on the work's subject: the hashes now on main.
5. When CI goes red on your commit, stop what you are doing, fix it, and push. Nothing else comes first.

An agent never stops or starts a certification run, and never holds a push to wait for one.

## The controller's loop

- After a batch of pushes, run the smoke (tier 2) on a checkout of the mains. It is for crashes, not for coherence.
- Watch the reds. Each repo's own CI runs on its push. The `integration` workflow (nina-testing) runs every two hours,
  and its scheduled runs are listed in agent-comm's `ci-repos.txt`, so `ci-nightly.sh` turns a red into a bus event.
- On a red, read the run's step summary. Each job lists the mains it ran (`repo sha author subject`); the
  commits since the last green run are the range. Bisect inside it if needed. Send the red to the commit's author
  with the failing test's name. That author fixes it first (step 5 above).
- Never add a ledger row to turn a red green. An ad hoc site gets a typed fix (see `reasoning-rules/GUIDE.md`).

## The integration workflow

`nina-testing/.github/workflows/integration.yml` checks out every Nina repo at main and runs three jobs:

| job | runs | against |
|---|---|---|
| `certify` | `nina-narratives/sitl/certify.sh`: images against goldens, scenarios against the baseline, the SITL's tests, the ontology's traces and generated set | every plugin and metis-worlds at main; metis-lang, metispy, catalog, loop and agent at their pins |
| `nina-live` | `./build.sh`, `vet`, `test -count=1 ./...` with `CI=true` (a rig runs or fails) | narratives and the plugins at main |
| `screens` | `npm test` (fake, phone, voice) and `npm run test:unit` (nina-kiosk) | nina-kiosk and the plugins' web folders at main |

It runs on a schedule (every two hours), by hand (`gh workflow run integration -R nina-ai-dev/nina-testing`), and on
a `main-moved` repository dispatch. A repo's CI can send that dispatch after a push to main, given a token with
access to nina-testing. The Metis pins in it follow the other workflows' pins: when they move in one, move them here.

## Traps

- A local run uses whatever sits beside the checkout. A stale sibling (an old office or google checkout) makes a test
  fail that passes on main, so check out the siblings at main first.
- `ontology/pysim.py` falls back to `~/repo/perotheia-packages`' venv (an old metispy) when no metis REPL sits beside
  narratives. Set `METIS` to a venv's `bin/metis` built at the CI's `PIN_METISPY`.
- When the ontology changes, the office's shipped image is stale (`shipped = built` fails). The change's author
  rebuilds it: see `release/GUIDE.md` for the build.
- Two runs of a workflow on the same branch cancel each other where `cancel-in-progress` is set (nina-narratives'
  catalog). A burst of pushes then leaves no result: run `integration` once the burst is over.
