# Nina's ontology, by reasoning domain

Design, 2026-12-01 (claudia, s-968cccb5). Compiled and simulated with metisc; not certified, not deployed, connected
to no plugin. Its place is nina-narratives (`ontology/`), next to `cognition/`.

Top-down: the knowledge first, then its consistency, then simulation, and only then any plugin.

| Domain | It knows | Needs |
|---|---|---|
| `kinds` | what there is: one tree, and which kinds are never the same thing | - |
| `qualities` | what can be observed and changed about a place, in levels; how it travels between spheres | - |
| `evidence` | which source is believed over which; what a disagreement means | qualities |
| `activity` | what can be done to a kind; which deeds are taken back easily; going on; waiting | kinds |
| `time` | what usually follows what; what a part of the day is for | kinds, activity |
| `resources` | what an occurrence uses up | kinds, activity, time |
| `influence` | what an occurrence does to a quality and what it cannot bear: causes, remedies, clashes, warnings, doubts | kinds, qualities, activity, time |
| `agency` | who may do what; what becomes of her own ideas | kinds, activity |
| `meaning` | how a concept from outside is tied to a kind | kinds |

Each domain is two files: `<domain>.llp` (the relations, their closure, the `flaw_*` relations that must stay empty,
the ports and the rules) and `facts.llp` (the knowledge: members and rows). `ontology.llp` composes all nine.

Rules of the house:
- A notion is defined in one domain. A domain that needs it lists the owner under `% needs:` and never repeats it.
- No individuals. Rooms, devices, people and times are the semantic world's; rules see kinds, qualities, levels,
  spheres, sources, deeds and roles.
- What can be derived is not stated. A remedy is any function that pushes a quality the other way: there is no table
  of remedies.
- Every domain says what would make it inconsistent, as Horn rules (`flaw_*`). Absence cannot be tested in LLP, so
  what is merely missing (an unmarked deed, an unordered pair of sources) is listed by the check, and held by default.
- Knowledge grows by a candidate row passing the gate (`check/ontology.py`, part 6) and then a person's approval.

Check: `METISC=... check/ontology.py > check/ontology-results.txt`.

Metis gaps met here: a file included by two files declares its relations twice (no include-once), so domains do not
include each other and the program that composes them fixes the order; a rule cannot test absence, so "all causes" is
got by spending one reading per explanation, and "nothing explains it" is the host's to see.
