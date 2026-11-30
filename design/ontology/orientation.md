# Orientation: Nina and the Metis world (for the ontology design)

Read-only references. The deployed, current tree is `~/repo/pascal-main/` (what Nina on this machine runs). Some
checkouts under `~/repo/` lag behind it; when two disagree, pascal-main is current. Never edit pascal-main.

## The pieces

| What | Where | Read for |
|---|---|---|
| Nina's runtime | `~/repo/nina-live` (you work here, branch `design/ontology`) | `ARCHITECTURE.md`, `docs/DOMAINS.md` (the domain catalog's plan), `core/core.go` (Call: a tool call through the rules), `app/app.go` (voice tools), `explain/` (narrating a trace from rules' `%%` lines), `cognition/`, `log/` (the event log: SQLite, streams, FTS5 episodes, `recall`) |
| Her rules (the catalog) | `nina-live/catalog/domains` → `~/repo/nina-narratives/devices` | one Metis package per domain: `<pkg>.llp`, `intent.yaml`, `domain.yaml`; `composition.yaml` (the director over the specialists) |
| The plugin packages | `~/repo/pascal-main/nina-ha-plugin/domains/` (lights, air, media, comfort, scenes; `shared/home_map.llp`, `shared/home_world.llp`, `iface/home.llp`) and `nina-google-plugin` (agenda) | the home's types (room, light, unit, tv slots), readings (`light_in`, `unit_in`), interfaces between packages |
| Her cognition packages | `~/repo/nina-narratives/workspaces/live/domains/` and `cognition/` | attention, commitments, curiosity, persona, self_model, situations, social: the agent-level ontology already started |
| Her story | `~/repo/nina-narratives/narratives/book-0*.md`, `AGENTS.md` | the books her domains are formalized from (people who come and go, promises, the house beyond the house, friendship) |
| The test apartment | `~/repo/nina-narratives/sitl/` (`real/home5`: an 8-room simulated Home Assistant) | how rules are certified with a real Nina |
| Metis, the language | `~/repo/perotheia-packages/metis-lang`: `spec/00-language-spec.md` (LLP), `spec/16-proposal-belief.md` (beliefs as levels), `spec/09`, `10`, `15`, `17`, `18`, `19`, `20`; `paper/metis.tex` | what is actually expressible: types, `pred`, `bwd` facts, `!`/persistent vs linear, `[dyn]`, `$` reads, `%%` sentences |
| metisc | `~/repo/pascal-main/perotheia-packages/metis-lang/src/metisc` | `metisc build .` in a package or composition folder checks and compiles |
| The semantic world | `~/repo/pascal-main/perotheia-packages/metis-worlds/libs/semantic-world` (Go under `go/home`) | readings → beliefs → levels; ports the rules read |
| Catalog conventions | `~/repo/perotheia-packages/metis-catalog`: `CATALOG.md`, `domains/ceptre/` (Ceptre ports: love_triangle, gossip, herstory), `paper/catalog.tex` | linear-logic worlds of people and stories, already in LLP |
| The loop | `~/repo/perotheia-packages/metis-loop` | how a surprise becomes a human-approved rule |
| The agent paper | `~/repo/perotheia-packages/metis-agent/paper/agent.tex` | a small model as narrator and supervisor of a certified runtime |
| Public overview | https://nina-ai-dev.github.io/architecture.html, https://metis-lang-dev.github.io | the two projects in a page each |

## What already looks like an operational ontology (start here)

- **Types and slots**: `shared/home_map.llp` (room r1..r8, light l1..l16, unit, tv), filled per home from Home Assistant's registries (`discover/` in nina-live).
- **Readings and beliefs**: `shared/home_world.llp` (`light_in(L, R)`, home mode, mood) and the semantic world's levels (sure/likely/unsure).
- **Action types**: every `cmd_*` verb in `intent.yaml` maps to a rule; outcomes are done or refused with a reason (a `%%` sentence).
- **Asked vs done**: a device command is "asked" until a reading confirms it (nina-live core.SentNote: the investigation's pending_action/confirmed, already in practice).
- **Interfaces**: `iface/home.llp`, the director's routing of a scene's wishes.
- **Commitments, attention, social**: the cognition packages.
- **Provenance**: the event log (every tool call, outcome, reading), replayed at each start.

## Rules for working here

- Branch `design/ontology` in `~/repo/nina-live`; your files in `design/ontology/`. Don't change other repos, Pascal's services, or anything deployed.
- No private data: Pascal's real home, people's names, accounts, places. Use the test apartment's names.
- LLP you write is illustrative unless metisc compiled it; say which.
- No sound: never make Nina speak (no typed requests to her panels).
