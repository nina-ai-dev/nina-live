# Changes made to Metis from this design (to recheck against every user of Metis)

Both are local branches, **not pushed and not merged**. The deployed tree (`~/repo/pascal-main`) is untouched, and
both checkouts are back on `master`.

## 1. A distinct pair with a constant side crashed the grounder

- **Symptom:** a rule such as `note [dyn] : declined(R) * R <> already -o sorry(R).` passes `--diagnostics`, then
  `--run`, `--wire` and `build` end with `Fatal error: exception Not_found`. Spec 00 §2 allows it
  (`distinct ::= VARIDENT "<>" ident`). File: `llp/limits/distinct_constant.llp`.
- **Cause:** the grounder looked both sides up as variables.
- **Fix:** a side that is not a variable of the rule is a constant and stands for itself.

| Repository (checkout) | Branch | Commit | File |
|---|---|---|---|
| metis-lang (`~/repo/perotheia-packages/metis-lang`) | `fix/distinct-constant` | 989b222 | `src/ground.ml`, `substitutions` |
| metispy (`~/repo/perotheia-packages/metispy`) | `fix/distinct-constant` | bea7ca3 | `metis/kernel/ground.py`, `_substitutions` |

**Checked:**
- metis-lang `make check`: ALL GATES GREEN (27 gates) with the fix.
- With the fix, `metisc --run llp/limits/distinct_constant.llp` fires `note[R=cannot]`.
- metispy's tests, in metis-agent's Python environment: 1118 passed, 57 skipped, 3 failed. The same 3 fail without
  the fix (`tests/kitchen/test_kitchen.py::test_intent_ordering_covers_the_recipe`,
  `tests/lang/test_closure.py::…[planner]`, `tests/test_cpp_parity.py::test_cpp_evaluator`), so they are not caused
  by it. I did not look into them.

**Not checked:** CI on either repository (nothing is pushed); the C++ runtime (it consumes ground programs and does
not ground, so it should not be affected, but I did not test it); metispy's own behaviour on the crashing file (I
changed the line by reading it; the reference had the same lookup).

**Who could be affected:** nobody whose programs compile today. Every existing `X <> Y` with two variables behaves
as before; only programs that used to crash now ground. No golden changes: metis-lang's gates compare every corpus
golden and pass.

**To recheck the whole corpus:** on each branch run the repository's own gate (`make check` in metis-lang, `pytest`
in metispy), then rebuild each user's images (metis-catalog, metis-worlds, nina-narratives' compositions) and compare
with their `image.golden`. No hash should move.

## 2. Found, not changed

- **Two specialists that take the same kind both get `handles`**, with no warning; the director base then picks
  one. A linker warning would help. For the architect.
- **A director with ontology rules of its own** (level 1 here) builds, but the linker still calls a hand-written
  director "transitional". A generated director would need a way to carry such rules.
