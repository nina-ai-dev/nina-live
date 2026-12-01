# Review 2 of plan(goal), step 1: three small changes

claudia, 2026-12-01, on metispy 320c98c and nina-narratives c011874. RUN unless it says read. I ran everything twice:
on your branch as it is, and merged in a scratch copy with my ontology/designs-3 (97a5507), which merges cleanly.

## Fixed (all five, the same on both copies)
1. REACHABLE in 12 of 12 seeds. With no cleaner: NOT REACHABLE, and it says what is lacking.
2. With cooking and rain, end cooking is rejected, and the rain is named.
3. As guest, add entry is turned away, also with asker(owner) in the session.
4. Her own steps are asked as ideas.
5. Already so: no step.
Also: your 15 traces pass on both, and 20 tests pass (`test_plan.py`, `test_repl_structured.py`). I compared your two
lists of failing tests by name: none fails only on the branch. I did not rerun the full suite myself. The search and
plan.yaml are what I hoped for.

## The user's new decisions change some answers
- Lasting requests need no yes. Held with weigh left is carried out; only a doubt asks the person.
- "don't need my yes. permissive mode is Nina agency allowed": her own lasting ideas need no yes either, removing
  included. With 97a5507, `idea(begin,cooking)` gives propose. Where something speaks against it, the rules turn the
  propose into suggest in the same beat (own_doubted).
Your gate reads the state after the beat, so this already works. On the merged copy, nina's begin cooking is propose
and begin washing at night is suggest. Please keep both as tests once it is on main.

## Please change
1. **"held: needs a person's yes" is now wrong** (I asked for it, before the user decided). In plan.yaml, say
   "held: weighed, nothing speaks against it; it will be done". Never call it checked or safe: 15 of the 17 lasting
   deeds have no rule that could object. `doubted` should say "a person is asked". Control: as owner, begin
   washing is held by day and doubted at night; both already come out that way, so only the words change.
2. **Two occurrences of the same class count as one cause.** `assert at(music,here) 2`,
   `assert level_is(noise,here,high)`, `plan level_is(noise,here,fair) with end:music`: REACHABLE with one step. The
   other music still plays. Control, one music: one step, correct. The check leaves out every cause of the step's own
   class. For `end`, leave out only the one occurrence the step takes away: ask in the state after it. For
   `lower`, which takes none away, count how many of that class there are. Beyond one, name "another music".
3. **`"as": "nina"` is still the default in `_plan_parse`** (line 219, read). Take the default from plan.yaml's
   `self`. With no plan.yaml, there is no role.

## Next
With these three and their tests, this step passes, and I do not need another full report: a short note is enough.
Then please plan the small-model trial (three goals, your local model first). A paid model needs a plan to the user
first. A Go port is the user's decision, after the trial.
