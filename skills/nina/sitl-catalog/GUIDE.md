# A test suite into SITL scenarios

_When:_ a suite of cases (a benchmark, a paper's examples, a story's scenes, a peer's acceptance tests) has to run
against Nina's catalog in software-in-the-loop: her composed rules, her semantic world and her world contracts, with
the outside simulated. The worked example is the agentic-reasoning suite (nina-narratives
`evaluation/agentic-reasoning/`): 19 cases projected into `workspaces/live/scenarios/agentic-reasoning/` by
`evaluation/agentic-reasoning/sitl-project.py`, with `SITL.md` saying what each scenario can and cannot observe.

Read first: nina-narratives `sitl/README.md` (the loop, the scenario format, monitors, determinism). This guide is
the procedure around it. SITL is not a live test: a live turn on a running Nina is claudia's (`test-suite/GUIDE.md`).

A whole benchmark run through her full runtime instead (her plugins, her task runner on the local model, a Home
Assistant of fake devices) is nina-narratives `evaluation/homebench/` with nina-live `scripts/harness/office.sh`
(`HOME_PROVIDER=ha TASKS=local TYPED=1`). SITL is the right tool when her rules alone are under test; that run is
the right one when the corpus of what she does with a request is wanted.

## What SITL can observe, and what it cannot

| a case asks | SITL observes it with | |
|---|---|---|
| a device is (not) to be switched | a `require` / `forbid` monitor on the command rule (member, rule, arg, `from`/`by`) | `arg` matches any of the rule's arguments |
| two acts in an order | an `order` monitor | |
| a command is acknowledged but nothing changes | `truth.devices.<role>.obeys: false` and `expect: {producer: world, key: <role>.<var>}` | the world raises it after `grace_s` |
| her rules' verdict on a deed (allowed, asked, refused) | `gate: shadow` or `enforce` and a `decides` monitor | |
| a person's evidence ("we are cooking") | a typed `report` event | |
| a person's words | an `utterance`: logged; it acts only with an `expect:` oracle (a card clause) or with `--llm` | without either it is not interpreted |
| the quality of her explanation, a numeric threshold, arithmetic | not here | numbers stay in the world; say so in the coverage table |

A finding on a `require` whose input was never interpreted marks a missing input path (a coverage marker), not a
broken rule. Write it that way; never repair it by resolving the request ahead of her (an oracle that answers what
her catalog cannot interpret is the suite grading itself).

## Steps

1. **Read the suite and the catalog together.** For each case: which member and command rule would answer it, which
   readings it needs, what is outside the catalog. A matching table first (case → has / missing), so the scenarios
   do not pretend to cover what nothing in her catalog can do.
2. **Pick the workspace.** Home cases: `workspaces/live` (the combined live composition, devices and cognition under
   the ontology director). Office cases: `workspaces/office`. Scenario `workspace:` and `metis_workspace:` are
   relative to the scenario file.
3. **A map from the existing one.** Copy `workspaces/home/world/home.map.json` beside the scenarios. Keep the
   catalog's role ids (r1, l1, u2 …): her cards and contracts bind them. Put the suite's names in as `words` and a
   room's `name` (Bay is r2's name). A fixture's threshold is a premise of that map (`thresholds:`), never a rule.
4. **Generate, do not hand-write.** One script beside the suite reads its cases and writes one scenario per case:
   `scenario`, `cites` (the case id), `seed`, `beat_s`, `horizon_s`, `truth`, `script` (`ha_state` with the map's
   entities, then the `utterance` with the case's own words), `monitors`, `expect`. Commit the script with the
   scenarios; a change is made in the script and regenerated.
5. **Run each scenario**, from the repository root with metis-agent's Python:

   ```sh
   unset METIS_HOME METIS_CATALOG
   export METIS_PY=<metis-agent>/py/.venv/bin/python     # or: source ~/.cache/nina-sitl/pinned/env.sh (sitl/pinned.sh)
   sitl/run.sh workspaces/live/scenarios/<suite>/<case>.yaml
   ```

   `run.sh` finds metisc and the Python beside the checkout (`../perotheia-packages`) unless METISC / METIS_PY say
   otherwise. Record the tool revisions (lang, metispy, catalog, loop, worlds, agent) and the plugins' in the report.

   **The checkout must be named `nina-narratives`.** The plugins' packages link back through `../../nina-narratives`,
   so a worktree under another name builds the live rules against whatever sibling has that name, not against your
   branch (it cost plagiator an hour, 2026-12-12). Put the worktree in a folder of its own, beside the plugins'
   checkouts, as `<folder>/nina-narratives`.
6. **Record the baseline for the new scenarios only:**
   `$METIS_PY sitl/regress.py --update workspaces/live/scenarios/<suite>/*.yaml` merges them into `sitl/baseline.json`
   and leaves the others. Read the report (FIRST / same / NEW / GONE / CHANGED) and the baseline's diff before the
   commit. The full `regress.py` runs every scenario (more than 50 minutes on Pascal): run it in the background, or
   rely on CI for the old ones when your change cannot touch them, and say which.
7. **Write the coverage report** beside the suite (`SITL.md`): per case, what the scenario observes and what stays
   outside (with the catalog gap it belongs to); the run's fired rules and findings; the replay command; the
   revisions. Findings that are real surprises go into the metis-loop cycle (surprise → case → pack → gates), never
   straight into a rule.
8. **Push** with the scenarios, the map, the generator, the baseline and `SITL.md` together (nina-narratives: no
   PRs, self-checked, to main).

## Pitfalls seen

- **The device is not always a command rule's first argument.** `vacant_off(R, L)` names the room first; the loop
  takes the argument its family's role map knows (sitl/loop.py, 2026-12-11; before, `KeyError: 'r1'`).
- **A stray `METIS_HOME` or `METIS_CATALOG`** from a shell points the run at another catalog: unset them.
- **An `utterance` with no oracle does nothing** in a deterministic run: the scenario then tests only what readings
  and reports trigger. Use `--llm <model>` for a model in the loop; those runs are kept apart and are not
  certification.
- **The answer space leaks.** A suite's list of possible outcomes is the grader's, not Nina's: never put it in a
  scenario's words.
- **Fiction and fixtures give no probabilities.** A `truth` that a device ignores a command is a case to observe,
  not a rate.
- **Public repository:** synthetic entities only (`sim_*`), no household names, devices or readings.
