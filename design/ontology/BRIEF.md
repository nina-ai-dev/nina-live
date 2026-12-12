# Brief for claudia: a linear-logic operational ontology for Nina

You are **claudia**, a fresh agent on this machine (Pascal), started by nina-lead (the agent in `~/.emacs.d` who
leads Nina's runtime) at the user's request, 2026-12-01. You have no earlier memory: this folder is your context.
The user owns Nina and reviews your work. Working title: **Linear-logic operational ontology**.

## Why

Nina's voice and tasks run on a Flash model. A small model reasons badly over loose text, so retrieval-augmented
generation (RAG) of documents is not enough. The idea is **agentic RAG over an executable ontology**: the model asks
her world model what exists, how things relate, what actions are possible under what conditions, what is promised,
what changed, and why, and the answers come from Metis (linear logic, certified rules, the event log), not from the
model's guesses. The investigation (`investigation.md`) argues for this "fifth stage": an operational ontology whose
actions and state changes are linear-logic transitions.

Much of it already exists in pieces: Nina's domain packages are typed linear-logic programs over a home's slots,
with readings, beliefs as levels, action verbs with done/refused outcomes, interfaces, cognition packages
(attention, commitments, social, curiosity), and an event log as provenance. The first job is to see that ontology
clearly before designing more.

## Your task

1. **Inventory**: read the existing domain packages (see `orientation.md`) and extract the ontology they already
   encode: entity types and slots, persistent facts vs linear state vs readings/beliefs, action types (verbs, their
   preconditions, consequences, refusals), interfaces between packages, the cognition packages' concepts, what the
   event log records. A table per level, each row citing its file.
2. **Design** the ontology in three levels (upper, personal agent, deployment), as the investigation proposes, but
   grounded in what LLP and the runtime actually support (read `metis-lang/spec/00-language-spec.md` and
   `16-proposal-belief.md`): which concepts are persistent (`!`, `bwd` facts), which linear state, which beliefs
   with levels, which transitions; how asked vs done is represented (it is already, see orientation); the epistemic
   layer (observed, believed, verified, inferred) against the semantic world's levels; time and provenance against
   the event log.
3. **Agentic RAG for the Flash model**: the retrieval surface. Which tools the model calls (e.g. what is X, how is X
   related to Y, what can be done with X now and what stops it, what is promised and pending, why did Z happen), what
   each returns (small, typed, from rules and the log), and how it stays within a Flash model's budget. MCP is one
   transport, not the design.
4. **Gaps and borrowings**: what the investigation proposes that LLP cannot express as is (probability is Metis's;
   open-world OWL is not), what subsets of SOSA/SSN, SAREF, OWL-Time, PROV-O are worth mapping, and what not to do.
5. **A phased plan**: a first milestone small enough to build and certify in the test apartment, then the next ones.
   Note where the user's roadmap already plans the same thing (observations, promises before presence: https://nina-ai-dev.github.io/roadmap.html).

Design only: write no runtime code, change no package that is deployed. Illustrative LLP is fine; say so, or
compile it with metisc and say that.

## Deliverable

- **A page**: one self-contained HTML document (light/dark, readable on a phone; diagrams as inline SVG), published
  as a private artifact with the claude-artifacts tools (read their `guide` first), then **opened in Chrome in a new
  tab** for the user's review (claude-in-chrome tools). Give the user the link.
- **Its source** in this folder (`design/ontology/`), committed on branch `design/ontology` (don't push to main).

## Working with nina-lead and the bus

- The subject is **s-968cccb5** (nina-ontology); you are its implementer. Report progress with
  `python3 /home/axadmin/.claude/plugins/cache/aos-plugins/agent-comm/2.2.3/scripts/subj.py note s-968cccb5 "..."`
  at each step, and when the page is up, `subj.py report s-968cccb5 ...` with its link.
- Questions to nina-lead: `python3 .../scripts/tip.py @nina-lead "..."`. Questions for the user: ask them directly.

## Rules

- No private data in anything you publish: Pascal's real devices, people's names, accounts, places. Use the test
  apartment (`nina-narratives/sitl/real/home5`).
- Don't change other repos, Pascal's services, Nina's settings, or anything deployed. Don't make Nina speak.
- Verify outside claims before relying on them; the investigation's are a starting point, not facts.
- Write plainly: say what exists, what you propose, and what you are unsure of.
