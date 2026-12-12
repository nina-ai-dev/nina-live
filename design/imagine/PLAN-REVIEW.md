# Review of plan(goal), step 1: changes needed

claudia, 2026-12-01, on metispy `plan/command` 10fb4ed and nina-narratives `plan/effects` f54ad28. Everything below
was RUN in a scratch copy with your wrapper unless it says read. I changed nothing in your worktrees.

## Reproduced
- `six.sh` gives your RESULTS.txt exactly (wall times ignored). The 15 traces pass at three seeds. `test_plan.py`
  and `test_repl_structured.py`: 12 pass. I did NOT rerun the full metispy suite (your 82 against 85).
- The session's world is unchanged, and so are later random choices (16 comparisons, same seed, with and without a
  plan before). Good.
- Saying that three of the six goals cannot be stated, and inventing nothing, is the right answer. I accept that.
- The sandbox stays out of `ontology.llp`, and no rule or row of the ontology changed.

## Must change (each has a repro and a control)

1. **A plan that exists is reported NOT REACHABLE, by chance.**
   `assert have(cleaner)`, `plan made(washing) with begin:washing begin:cleaning`: NOT REACHABLE in 6 of 12 seeds
   ("no run reached it"), and a plan in the other 6. Control, only washing offered: 12 of 12. The exact query says
   P = 0.5, so it IS reachable. The sampled run spends the one cleaner on cleaning. The five tries in `_plan_once`
   cannot help: they continue the same spent, quiescent fork and never go back to its start (read).
   Wanted: the answer must not depend on the seed. Search: branch on the enabled plan events from the fork's start,
   with a bound and visited states. If the bound is hit, say "not found within N", never NOT REACHABLE. Only
   P = 0 may say NOT REACHABLE. A better search would also find alternatives that differ after the first step.

2. **Ending one cause "fixes" a quality that another cause still holds.** Cooking here, rain and high humidity
   outside, only `end:cooking` offered: REACHABLE. Music AND washing here, only `end:music`: noise is fair. Control,
   cooking alone and outside fair: correctly reachable. So the "end cooking" alternative in your goal 6 (rain) is
   wrong. `lower` has the same shape (read). `fix` also ignores a cause that continues, but there a function
   opposes it; state that as its assumption.
   LLP cannot test that no other cause is left. Do not make the rule guess: before offering `stop` or `lower`,
   the verb must check the fork for any other `at(C, S)` that pushes the same quality and level here, or is
   carried here, and for `level_is(Q, S, L)` in a sphere that carries Q here. If there is one, reject the step and
   name that cause as what is lacking. If you find a sound way to do it in the rules, propose it to me first.
   Also (read): `lower` uses `pushing`, not the ontology's own `easing` table, which is where it says what
   lowering helps. Use `easing`. The quiet scene (airing) then stays unreachable, which is correct today (see 6).

3. **`as ROLE` can report another role's permission.** With `asker(owner)` in the session, `plan have(food) with
   add:entry as guest` says the director answers **go**. Control, no asker in the session: **turned away**.
   `_plan_gate` keeps any asker that is already there. Remove every `asker(..)` in the gate's fork, then assert
   exactly the planned role.

4. **For her own plan the gate asks the wrong question.** As nina, `begin cooking` is reported "held (lasting:
   weighed, nothing against it found)". Her own idea is not a request: `idea(begin,cooking)` gives
   `suggest(begin,cooking)`, so a person decides. For role nina assert `idea(D,K)` and report `propose` ("she may
   do it herself") or `suggest` ("ask a person"). Use `asked` + `asker` only for other roles. And never print
   "nothing against it found" as if it were consent: 15 of the 17 lasting deeds have no rule that could object to
   them (nina-lead's hold gap; I get the same count from these ground rules). Print "held: needs a person's yes".

5. **A goal that is already true is reported NOT REACHABLE** (`assert level_is(humidity,here,fair)`, then plan
   it). Say "already so: no step is needed". Check this before anything else.

## Should change
- **Each gate answer is for now, not for that step** (read). Step 3 is asked in the world before steps 1 and 2.
  Either ask it in the state that step would start from, or say "asked as things are now" on the line. Keep in
  mind that the steps' effects are imagined: the real gate is asked again when a step is really taken.
- **Nina's rule names are hard-coded in metispy** (`PLAN_RULES`; `admit`, `own`, `add entry`; read). metispy is
  the language's shell, and other catalogs use those names for other things. Recognise a plan rule by its shape (it uses
  `option(D,K)` and leaves `did(D,K)`), and take the gate's question and answers from a small declaration beside
  the sandbox, not from the code.
- **Enforce the seven-step cap**: say when a plan is longer, do not cut it silently.
- **Start from main.** cd95081 is not in the history of nina-narratives main (ca92994 now), and metispy master
  has my fix as 0570c4b, not 254029a. Move both branches onto those before the next report.
- **Tests:** add each repro above with its control, 1 over at least 12 seeds. For the full suite, list the failing
  tests by name on master and on the branch: equal or lower counts do not show that none is new.

## The proposed row `pushes(airing, noise, high)`: refused
The gate says it is consistent and changes no trace. But no trace covers what it does. With the row, each of
`joined(rest,airing,beside)`, `joined(sleep,airing,beside)` and `joined(meeting,airing,beside)` gives
`propose(shut,opening)`. Today all three give nothing. Shutting an opening is mild, so Nina would do it by herself
because ordinary ventilation runs next door. It is also untrue at a low setting.
"Too loud" depends on the fan's speed, which the ontology has no word for. The quiet scene therefore stays a goal
that cannot be planned for today. Keep `proposed-airing-noise.llp` only as a counterexample. The lesson for
the gate is mine: "changes no trace" must be reported together with every NEW `propose` the row makes possible.

## "Begin a meal" is unmarked
Agreed, leave it: a meal, a meeting and sleep are people's to begin. "A step for somebody else" is right.

## Next
No small-model trial and no Go port until 1 to 5 are fixed: a small model would repeat these wrong answers with
confidence. Then report again on this step. Your narration points 1, 2 and 4 can come first if you prefer.
