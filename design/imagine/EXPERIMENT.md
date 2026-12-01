# What Nina's ontology can answer on the impossible catalog, and whether a plan can be formed

claudia, 2026-12-01, for the user. An experiment by hand: no model, no Nina, nothing deployed. Every claim is
labelled classified (my reading of a scenario's text), run (in the metis shell), or proposed.

## 1. The question

The ontology began as a way to give a small model more than its local understanding. Before designing an "imagine"
interface, which kinds of question do the books actually put to Nina, and how many could today's ontology answer?

## 2. Method

- **Classified:** all 85 scenarios of the impossible catalog (`sitl/real/impossible`, read from the checkout at
  `~/repo/redesign/sitl-w5`), each by the ONE kind of reasoning it needs most, and by whether today's ontology
  answers it: now, with rows (the mechanism exists, knowledge or a small rule is missing), or not at all. The
  per-scenario table is `table.md`. It is one reader's judgement and was not checked by a second.
- **Run:** fourteen of them asked of the composed ontology in the metis shell, by hand (section 4).
- **Run:** a planning sandbox over the ontology (section 5).

## 3. What the 85 need (classified)

| Need | Scenarios | Answered today | Mechanism there, rows missing | Outside the ontology |
|---|---|---|---|---|
| What is known: evidence, sources, not guessing | 24 | 4 | 13 | 7 |
| Social and privacy: who may know, whose turn it is | 24 | 0 | 1 | 23 |
| Memory, commitments, temperament | 20 | 0 | 2 | 18 |
| Would: a request against her rules | 9 | 5 | 3 | 1 |
| Plan to a goal | 6 | 0 | 3 | 3 |
| What if, foresight | 2 | 0 | 2 | 0 |
| **All** | 85 | 9 | 24 | 52 |

- **The books rarely ask "what if".** Two of 85 need foresight and six need a plan. No scenario needs a Pearl
  counterfactual about the past.
- **Most of what she gets wrong is not about the home at all.** 44 of 85 are social, privacy, memory or
  commitments. Of the 16 the extractor marked impossible, 12 are these. They are the cognition's members and the
  security ontology the user announced, not this one.
- **The largest group the ontology can reach is "what is known".** 24 scenarios, 17 within reach. They turn on
  where a claim comes from: a command sent is not a device running; a reaction is not consent; two reports from
  one announcement are one source; presence is not a person, and not availability.
- **The holdout chapters:** 12 scenarios; 5 within reach (3 would, 1 known, 1 plan), 6 memory or social.

## 4. Fourteen, asked by hand (run)

Right, as the book has it:
- a guest adds to the household's list: turned away;
- good night: the scene and the light go ahead; pausing a video goes ahead;
- told the mushrooms are finished, against what she assumed: the report stands; with dinner planned she proposes
  an entry on the list;
- his appointment has started and presence says he is home: the sensor stands over the calendar (a surprise);
- humid with nothing known: no conclusion, left for the model (she asks);
- a guest asks her to cook: held and weighed, and nobody in the home offers it.

Wrong or silent:
- **her idea to change the home's mode: she would do it herself.** The book's Nina offers a proposal and installs
  nothing, because he forbade it. The ontology has no "he said no to this": a standing preference is not a row.
- **her idea to put an appointment in other people's calendar: she would do it herself.** It should be lasting: it
  touches other people. A row to change.
- **dinner is coming and cooking has not begun: nothing.** The rules only look forward from what just ended, not
  backward from what is coming. This is the planning gap of section 5.
- **music begins while a guest who dislikes jazz is there: nothing.** A person's taste is not a quality of a place.

## 5. plan(goal): can a sequence of deeds to a desired state be found? (run)

Yes, with what Metis already has, and one missing piece.
- **What exists:** `query GOAL N` answers whether the goal is reachable (and says "impossible: no event can
  produce it" when it is not); after a run, `why GOAL` gives the firings that led to it, in order, with the
  irrelevant ones pruned. Together that is a plan.
- **What is missing:** rules for what a deed would DO. The ontology says what an occurrence does to a quality
  (`pushes`), what it uses up, what follows what; it has no rule that carries a deed through to its effect,
  because in the real home the world does that. A sandbox needs them.
- **The sandbox** (four rules derived from the ontology's own tables, `plan/world.llp`): a deed she may try is an
  `option(deed, class)` token.
  - Goal "humidity here is fair", with dehumidifying, heating and airing as options: reachable; plan: begin
    dehumidifying. The two others are left unused.
  - Goal "a meal", food short, options add an entry, begin cooking, begin a meal, begin music: reachable; plan
    in three steps: add the entry, begin cooking, begin the meal. Music is left unused.
  - The same without the option to add: impossible, said at once.
  - Each answer tracked 1 to 7 of about 1,980 atoms.
- **Limits, known now:** deterministic rules give one plan, not the best of several; no durations, so "in time for
  seven" is the semantic world's arithmetic, not a rule's; a plan is a proposal, and every step still goes through
  the director's gate (a lasting step is held); the sandbox must never touch the real director's state.

## 6. My reading (proposed)

1. Do not build a general "imagine" bridge yet. The catalog does not ask for it.
2. Build `plan(goal)` small: it covers the six plan scenarios, the dinner-clock gap, and "restore the settings
   after an outage", and it is cheap because the instruments exist. Task: `PLAN-TASK.md`.
3. The larger win for a small model is in "what is known": give its context the origin of each claim (sensed,
   reported, forecast, inferred, assumed) and the ticket states (sent, confirmed). 13 scenarios need rows there.
4. Two rows to change now (I will put them through the gate): adding an appointment is lasting; a standing "no"
   from a person needs a place (a design question for the security ontology).
5. The 44 social and memory scenarios are the real roadmap, and belong to the cognition and the security ontology.
