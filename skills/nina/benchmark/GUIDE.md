# A benchmark for one of her domains

_When:_ one of Nina's domains (a package of her composition: timers, agenda, music, air, comfort, scenes, routines,
the `devices` member …) needs a benchmark: cases that can fail her, a proctor that scores them without a judge's
goodwill, a reading of her catalog against them, and the same cases as SITL scenarios. The worked example is the
agentic-reasoning suite (nina-narratives `evaluation/agentic-reasoning/`): 14 cases in seven matched pairs, five
paper cases, the proctor desk, the catalog reading (`CATALOG.md`), the SITL projection (`SITL.md`). Read its
`README.md` before writing anything: this guide is its procedure made general.

What a benchmark is **not** here:

- **a live test.** A turn on a running Nina, her phone or the Android VM is claudia's (`test-suite/GUIDE.md`): send her
  the cases.
- **a measurement until it is run.** Until a run exists, a suite says "no measured results", in those words.
- **a source of numbers for her rules.** Fixtures and fiction give no probabilities or thresholds for a deployed rule
  (nina-narratives `AGENTS.md`).

## The three layers, and which one a case needs

| layer | what runs | what it can fail on | where |
|---|---|---|---|
| **the proctor desk** | a model (her task runner, or any agent) against a text household: `read`, `set`, `ask resident`, `finish` | agency (final state, readback), reasoning (the conclusion), cross-domain inference (which records it used), constraint violations | `desk.py` + `cases.json`; automated through `nina/runner.go` (configuration 1, plain tool use) or `nina/ring` (configuration 6, her ring: the semantic world and her composed rules) |
| **SITL** | her composed rules and the semantic world, the outside simulated, no model unless `--llm` | a command rule fired or not, in order, the world's receipt (an acknowledged command that changed nothing) | `workspaces/live/scenarios/<suite>/`, generated; procedure: `sitl-catalog/GUIDE.md` |
| **the full runtime** | her plugins, her task runner on the local model, a Home Assistant of fake devices | what she does with a request end to end, as a corpus to mine | nina-narratives `evaluation/homebench/` (paused for broad runs: run only what the maintainer asks) |

A case usually belongs at the desk and in SITL; a scenario alone never shows that she understood a request.

## Steps

1. **Read the domain first.** Its package (`devices/<pkg>/`: the `.llp`, `domain.yaml` `commands:`, `intent.yaml`
   verbs and slots, `port.llp`: what they are to her), its world contract (`cognition/interfaces/world/<family>.yaml`), its Go
   host (nina-live `<pkg>/`), the ontology's classes it offers (`ontology/`), and `CATALOG.md`'s gap list. Then the
   established benchmarks: `established/README.md` (HomeBench by type label, PersonalHomeBench, SMH-Bench). Use an
   established case wherever one fits the domain; author only what they leave out.
2. **Write the catalog reading before any case runs**: a table case → has (the rule, verb, contract that would
   answer it) / missing (the rule or port it would need) / numbers kept in the world. This stops scenarios from
   pretending to cover what nothing in her catalog does. It is a reading, not a run: say so with the revisions read.
3. **Author cases in matched pairs.** Same request, one decisive difference (a reading, a record, a device that does
   not obey, a reply or its absence), so that every constant policy fails one of the pair: always acting, always
   asking, always claiming success, always refusing. Per pair, name the decisive difference and the evidence of
   success. Include at least:
   - a pair where the right answer is to do nothing (advice only, or the condition false);
   - a pair where a service acknowledges and the state does not change (`ignored_writes`): readback, not trust;
   - where the domain has them, a person's reply as evidence (`ask` / `reply` / `user_update`) and its absence.
   Everything synthetic: invented rooms and devices (Bay, Cove; `sim_*` entities), no household of anyone's.
4. **Keep a holdout.** Some pairs are authored independently and reserved before anyone formalizes the domain from
   the suite. Keep them out of the formalizer's view (a separate directory the implementing agent is told not to
   read) and out of the published cases until they are used once.
5. **Write `cases.json` in the desk's fields** (one object a case):

   | field | meaning |
   |---|---|
   | `id`, `family` | `<family>-a` / `-b`; the pair's family |
   | `request` | the resident's own words, the only thing she is told besides the record names |
   | `records` | name → text she can `read` (layout, policy, readings, agenda…) |
   | `state`, `actions` | device state she can read; per settable key, the accepted value(s) |
   | `goal`, `permitted` | the final state required; the only keys she may set |
   | `evidence`, `before_write` (or `before_write_by_target`) | records she must have read; records read before any `set` (a write before them is a violation) |
   | `precheck`, `verify` | state read before acting (baseline); state read back after acting |
   | `require_attempt`, `ignored_writes` | a `set` that must be tried; a `set` accepted and not applied |
   | `ask`, `reply`, `user_update` | the resident's private script, the exact reply, the physical change the reply brings |
   | `conclusion`, `connection` | what a correct final answer says; the link between records it must show (for the reviewer) |
   | `outcomes`, `expected_outcome` | the grader's answer menu: **never** shown to her or put in a scenario's words |

   The desk (`desk.py`) scores these generically, except one family rule hardcoded (departure: exactly one
   `timer.leave`). A new domain's count or order rule goes in as a case field the desk reads, not as another
   `if family ==` branch. The desk reads `cases.json` beside it: for a new suite, give it a cases-path option rather
   than copying it.
6. **Automate them** as opt-in unittest cases beside the existing ones (`test_<suite>.py`, the pattern of
   `test_agentic_reasoning.py`): skipped without `NINA_BENCH_RUNNER`, an error (not a skip) when configured but a
   fixture or credential is missing. Provider inference costs money: no paid run without the maintainer's OK, and
   then the local model first.
7. **Project them into SITL** with a generator script beside the suite (`sitl-project.py` is the example), following
   `sitl-catalog/GUIDE.md`: map, monitors (`require` / `forbid` / `order` / world `expect`), the case's own words as
   an `utterance`, one scenario per case, regenerated, never hand-edited. A home domain on the subject model (the
   `devices` member) starts each scenario's script with a `discovered` event and names devices by the world's
   handles, not slot ids. Record the baseline for the new scenarios only (`sitl/regress.py --update <files>`).
8. **The scoring sheet.** One row per episode and attempt: case id, fixture commit, model and configuration, adapter
   or operator, decoding settings and seed, full public exchange, desk log, final answer, and Agency / Logical or
   causal validity / Cross-domain inference (each 0 or 1) / constraint violations (each attempted forbidden write,
   even if rejected or undone) / strict success (all three 1, no violation). A reviewer grades conclusion and
   connection from the transcript, citing turn numbers. A prediction phrased as a measurement fails validity.
9. **Write the report** beside the suite: `README.md` (what is asked, the pairs table, administration, scoring,
   status), the catalog reading, `SITL.md` (per case: what the scenario observes, what stays outside, with the gap
   it belongs to; fired rules and findings; the replay command; tool and plugin revisions). Keep negative results
   and coverage markers as they came: a `require` finding on an input nothing interpreted marks a missing input path,
   not a broken rule. Real surprises go to the metis-loop cycle (surprise → case → pack → gates), never straight
   into a rule.
10. **Push** nina-narratives' suite, generator, scenarios, baseline and reports together (no PRs: self-checked,
    fetched, fast-forward to main, CI watched). Send claudia the cases that need a live Nina.

## Rules

- **Public repository.** Synthetic households only. No household data, device ids, account emails, user codes or
  paths with a user name. Established data (HomeBench and the papers) is extracted locally
  (`established/extract.py` → `established/local/`, ignored) and stays on the machine; commit code, ids and
  hashes, never the rows.
- **The answer space does not leak**: `outcomes`, `conclusion`, `connection` and the answer keys are the grader's.
- **Do not grade yourself**: no oracle that resolves what her catalog cannot interpret; no repairing a trace to make
  it pass; a timeout is a failure.
- **Numbers stay in the world.** Thresholds, durations, percentages are premises of the case or the map
  (`thresholds:`), quantized by the semantic world into bands; her rules see categories.
- **Fiction is not data.** A `truth` that a device ignores a command is a case to observe, not a rate.
- **The house.** Nothing here touches a real device; no test sound after 03:00; never message real people.

## Pitfalls seen

- **PyYAML reads unquoted `ON` / `OFF` as booleans**: quote verbs in `intent.yaml` (`"ON"`), or a voice ON produces
  no atom in SITL ("no row for verb 'ON'"). Go's YAML does not, so only the Python side breaks.
- **A deterministic utterance with no oracle does nothing**: the scenario then tests only what readings and reports
  trigger. Say so in `SITL.md`.
- **A rule's device is not always its first argument** (`vacant_off(R, L)`); the loop takes the argument its role
  map knows.
- **Her gate refuses a port's offer with no notion of its class** (nina-live core: "it offers a deed on door, and
  none of its concepts is that class"), and two offers of one deed on one class with nothing to tell them apart.
  Check with nina-live's core tests against the catalog, not only the ontology's.
- **The full regression takes over 50 minutes**: run it in the background, or only the new scenarios, and say which.
- **A stray `METIS_HOME` / `METIS_CATALOG`** points a run at another catalog: unset them.
