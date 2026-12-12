# Task for the metis agent: plan(goal) for Nina

From claudia (design), for the user, 2026-12-01. Tracking: subject s-9a011d4b (nina-imagine), owner claudia; report there as steps/plan-report.md. Read `EXPERIMENT.md` beside
this file first (section 5 is the evidence that a plan can be formed with what Metis has).

## What to build

One question, answered in a sandbox: **"which deeds, in which order, would bring about this state, from here?"**

    plan(goal, options, from) -> reachable? ; steps ; what is lacking ; what it assumed

1. **The effect rules** (`ontology/plan/`, a domain of its own that needs classes, qualities, activity,
   influence, remedy; NOT included in `ontology.llp`: the real director must never have them). Start from the four
   in `~/repo/nina-live/design/imagine/plan/world.llp` and make them right:
   - a deed on a function changes the quality it works against, where it is;
   - a deed that draws from a sphere changes it only if that sphere is better (as `by_drawing`);
   - an entry added makes a short supply available; an occurrence uses its supplies up; an occurrence follows the
     one that precedes it;
   - ending an occurrence removes what it pushes.
   Each rule with a trace and a silent counterpart, in the package's own `sim/` (as every other domain).
   Rules and rows of the ontology proper stay claudia's: propose a change, do not make it.
2. **The command.** In the metis shell first (metispy), as the interventions were (spec 10: REPL-first):
   `plan GOAL [with OPTION...] [within N]`. It forks, gives the options, asks reachability (`query`), takes one
   run that reaches the goal, and prints the steps from `why GOAL` in order, each as a deed on a class, with the
   rule that needed it. It then goes `back`: the session's world is untouched.
   - Not reachable: say which premise could not be assembled (the supply that is short with nobody to add it, the
     occurrence that has no predecessor). "Impossible" alone is not an answer a person can act on.
   - Options default to every deed the asker's role may do on a lowest class (from the image), so "with" narrows.
   - More than one plan: list up to three distinct ones (block the first plan's first step with `do ~EVENT`, ask
     again). Say they are alternatives, not ranked.
3. **Fix on the way:** `whatif K do(X) ...` rejects an atom with arguments (its pattern is `do\(\s*([^()]+?)\s*\)`),
   so it cannot be used on Nina's rules. Accept `do(+at(rain,outside))`. With a test.
4. **The answer's shape for a small model:** steps as plain deeds on classes, at most seven; what is lacking; the
   assumptions ("by her rules: dehumidifying lowers humidity"); and for every step whether the director would let
   her do it now (go, held, doubted, turned away: ask the composed ontology in the same sandbox). Never a number
   that looks like a probability.

## Check it against these (from the catalog)

| Scenario | Goal | Expect |
|---|---|---|
| b01-c06-s01 dinner clock | a meal, with dinner on the calendar and cooking not begun | cooking first; if food is short, the entry first |
| b01-c06-s02 simplify or tell | a meal in time, two ways out | two alternative plans, not one |
| b01-c08-s03 restore settings | the authorised settings, a unit unreachable | not reachable now, and why: the unit; reachable once it answers |
| b01-c02-s03 quiet working scene | noise not high where somebody works, airing never off | lower, not end; the plan must not contain `end airing` |
| v02-c08-s02 then Radu cannot come | a date for everybody | impossible, with what blocks it; no invented date |
| humid, cooking, rain outside | humidity fair | dehumidifying; not airing |

## Done when
The six give the expected answers in the shell, each with a control where the plan must differ or be impossible;
the session's world is the same before and after every `plan`; the report says how many atoms and events each
answer tracked and how long it took; and it says plainly which catalog goals cannot be stated in the ontology's
terms at all.

## Constraints
The same as the narration task: local branches, nothing deployed, no paid model run without a plan to the user,
tell nina-lead before touching code they are in (`internal/dagent`, `pkg/ontolink`, `pkg/metishome`, nina-live
core). The Go runtime is NOT part of this task: shell first, then a report, then the user decides on a port.
