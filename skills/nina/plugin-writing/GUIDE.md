# Writing a plugin, ontology first

How a new field reaches Nina: the field in her ontology, then a provider plugin, its adapter, then her skill. Written
from the first plugin made this way, travel (`nina-travel-plugin`, 2026-12-09). The design is nina-narratives
`methodology/ONTOLOGY-FIRST.md`; the worked example is `methodology/TRAVEL-PROTOTYPE.md`.

Two kinds of plugin, one path:

- an **interface plugin** gives her a port she already has (a home provider, her agenda, her mail);
- an **agent-loop plugin** gives her tasks' agent (pi-core) tools for a field she had none for (travel). Ideas for
  these come from OpenClaw's skills; the code never does (see step 1).

## The order

| Step | Where | Done when |
|---|---|---|
| 1. Read the sources | a scratch folder | you can name the field's entities, their fields and links, and what each operation is |
| 2. The field | nina-narratives `ontology/`, a branch | `check.py` says CONSISTENT, alignment 0 findings, traces pass |
| 3. The provider | a new repo `nina-<field>-plugin` | its tests pass in her module host |
| 4. The adapter | the plugin's `ontology.yaml` | `ontology/providers.py --strict <plugin dir>` says tied |
| 5. In her | a local marketplace, then the real one | "N tools for her tasks" in her log, a call answers |
| 6. Listed | nina-plugins | the marketplace check passes with `--ontology` |

Step 2 must be on nina-narratives main before step 6: the marketplace check reads main's ontology.

## 1. Read the sources

Other people's skills and clients are evidence of what the field is, nothing more.

- Fetch them as text into their own empty scratch folder; read with `python3 -I`; **never run them**. OpenClaw's
  registry (`clawhub.ai/api/v1/skills/<slug>`, `…/file?path=SKILL.md`) lists each skill's files; the awesome list
  (VoltAgent/awesome-openclaw-skills) names them by category. Many are flagged suspicious: port the idea.
- From each: the nouns in its answers (the fields its code reads from the service's JSON are the best witness), the
  links between them, and every operation with whether it only reads or changes something for the person.
- Read the service's own usage policy before choosing it (key or none, commercial use, attribution, rate, what the
  client must send). Take conditions that need the maintainer's word (non-commercial, a licence) to them before
  publishing.

## 2. The field in her ontology

Work on a branch of nina-narratives, in your own worktree. `ontology/README.md` and `check.py`'s output are the
reference; the rules below are the ones that bit.

- **Classes** (`classes/facts.llp`): put each entity under an existing class when one fits (a carrier is a
  `service`, a price or a timetable's answer a `statement`, a ticket a `record`, a stop a `place`); add a class only
  for what the rules must tell apart. Say what each new class is never (`disjoint`). Individuals (this train) are the
  world's, never the ontology's.
- **Deeds** (`activity/facts.llp`, `agency/facts.llp`): a read is no deed. A change for the person is a deed on a
  class, marked mild or lasting, with its undoing (`undoes`); say who is barred from it. Paying is not a deed.
  `flaw_mark`: a class may not inherit both mild and lasting for one deed.
- **Relations between occurrences** go in `influence/`: a quality at a level (`pushes`, `minds`), or one
  occurrence bad for another (`spoils(disruption, journey)` gives `threatened(..)`).
- **Outside names** (`meaning/align.yaml`): every new term needs an IRI that answers 200, or `nina_only` with a
  reason.
- **The entity model** (`fields/<field>.yaml`): each entity with its class, fields, links, and which source names it
  how; each operation as `read` or `{deed, class}`; under `open`, what the field needs that the ontology cannot say.
- **Her skills' table** (`provides.yaml`): the field's skill with its classes.
- **Check**: traces beside the domain (`<domain>/sim/NN-….repl`, then `pysim.py --update <domain>`), each with a
  control that must give nothing; a new flaw kind gets its bad row in `check.py`. Then the whole `check.py` (about
  five minutes; `METISC` and `METIS_LANG_DIR` set): 0 flaws, alignment 0 findings, CONSISTENT.
- An ontology change on main re-pins the composed images (a certification run). Until then the field stays a branch.

## 3. The provider

A WASM module on her contract (nina-live `wasmplug/ABI.md`): her facilities do HTTP, JSON, settings and the log; the
module carries no frameworks (no `net/http`, `encoding/json`, `fmt`, `os`). Start from the smallest sibling
(`nina-search-plugin`, `nina-travel-plugin`): `cmd/<module>/main.go` is the edge and is copied; `plugin/` is yours.

- Tools are named after the field's operations (`travel_stops`, `travel_journeys`), and answer in the field's
  entity names, not the service's (`means`, `platform`, `disruptions`; never `routeShortName`).
- Read first. A tool that changes something is a separate tool, so the adapter can mark it a deed.
- Name the client honestly in its User-Agent (name, version, the repository); never pose as a browser. Name the
  source in every answer when the service asks for attribution. Cap what it asks of a community service.
- Read values through her JSON facility by path (`legs.0.from.name`, `legs#` for a count); take one member into a
  second buffer and ask inside it. Numbers come back as she writes them (`4.8E1`): parse and format them yourself.
- Tests: unit tests for the pure helpers; `moduletest/` loads the built module in her own module host
  (`wasmplug.Load`) and serves the service's answers from **invented** test data shaped like the real ones. Every
  test has a control. One opt-in test (an env variable) asks the real service a handful of times.
- `plugin.yaml`: `kind: endpoints`, `category:` (its place in her settings' tree: one of the marketplace listing's `categories`,
  `skills/home`; copied in its entry there), `module: {wasm, mcp: true, tools: […]}`; the tools' descriptions are what her
  agent reads, so say what each answers, in what units and time zone, and what it does not do. `line:` is what her
  charter says of it.
  `requires:` the plugins it cannot work without, each a name or a list of alternatives (any one will do):
  `requires: [google-services, [home-assistant, tuya, prana]]`. Installing it is refused, naming what to install
  first, until each is installed; nothing is installed for it. The last of a requirement is not uninstalled under it.

## 4. The adapter

`ontology.yaml` beside `plugin.yaml`:

```yaml
ontology: nina_ontology
entities: {stop: {class: stop}, journey: {class: journey}}
tools:
  travel_stops: read                              # or: own | {deed: reserve, class: journey}
provides: {travel: [journey, stop]}
```

Every tool is named: Nina hides a tool its adapter does not name, and asks her rules before a deed
(`app/adapter.go`, `core.JudgeDeed`). `nina_*` tools are her own and are not listed.

## 5. In her

Nothing changes in nina-live for an agent-loop plugin. The path: `plugin_install <name>@<marketplace>` takes the
folder at the listed commit and the `.wasm` from the release; her supervisor loads the module with no restart and
serves MCP for it; `listTools` passes its tools through the adapter; each task gets the tools of the plugins ready
then (`Tasks.SetCatalog`), less what her premises refuse.

Prove it on the host before any device: a local marketplace folder (`.nina-plugin/marketplace.json` with
`"source": "./plugins/<name>"`, the plain-Go wasm in its `bin/`), installed in an app test as
`app/searchplugin_test.go` does. Look for "N tools for her tasks" and call one. A spoken request end to end is a
case for the test suite (`test-suite/GUIDE.md`): send it to its queue.

## 6. Release and listing

`version:` in `plugin.yaml` equals the tag; the release workflow builds the TinyGo module. Then the marketplace
entry (name, version, the commit's sha) in nina-plugins, checked with
`scripts/check.py . --fetch --ontology <nina-narratives>/ontology`. Creating a public repository and publishing are
the maintainer's word.

## What went wrong the first time

- The marketplace entry was ready before the field was on main: the check failed on classes main did not have.
- The first live answer showed coordinates as `4.818519E1`: her JSON facility's numbers, not formatted.
- A warning rule (`threatened`) fired in traces but the runtime kept only `foreseen(` as context: a new conclusion
  needs its name in metis-runtime `ontolink` too.
- Nothing tells her world of a disruption by itself: a provider answers when asked. A warning needs a watch that
  asks again; that is her skill's part, not the plugin's.
