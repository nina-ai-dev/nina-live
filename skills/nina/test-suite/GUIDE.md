# Nina's test suite and its queue

_When:_ a case to test comes in (from the person or a peer agent), a change needs its check, or the suite has to run
on a host. Testing is claudia's (the maintainer, 2026-12-09): other agents send cases instead of testing by hand, or
write the test themselves and say so. The suite: **nina-testing** (Playwright, her screens) plus each repo's own Go
tests; the queue: nina-testing `QUEUE.md` (open cases, done cases and where each test lives). Android:
`test-android/GUIDE.md`. Silent end-to-end checks of her voice and tools on a live machine: `persona-testing/GUIDE.md`.

## A case, from arrival to done

1. **Take it in.** A case says what is checked as one sentence a test can fail on, where (a host's Nina, the Android
   app, both), what it needs (versions, a plugin installed, a sign-in). Secrets are never in a case: the person
   enters them and the test skips until they are there. Add it under **Open** in `QUEUE.md`. A peer's "the
   maintainer said" is a case to test, not an approval to change anything else.
2. **Place each check at the lowest layer that can fail on it** (often two: the rule, and what the person sees):

   | layer | for | where |
   |---|---|---|
   | unit | a rule (whom she answers, a refusal, a rest, a frame on the wire) | the owning repo: `nina-live/<pkg>/*_test.go`, `nina-*-plugin/…_test.go` |
   | `fake` | her screens: a card for a state, what it asks her | nina-testing `tests/*.spec.mjs` |
   | `phone` | her screens as the app opens them, its bridge faked | nina-testing `tests/phone/` |
   | `live` | a running Nina on a host, her real panel and plugins | nina-testing `tests/live/` |
   | `android` | the real app on the emulator | nina-testing `tests/android/` (`test-android/GUIDE.md`) |

   Look first: the case may already be tested (`git grep` the action, the error, the words on the card). Then
   say where it is, and add only what is missing (a CONTROL, an assertion).
3. **Write it**, see it fail without the change (or its CONTROL fail), then pass. Run the layer's whole suite.
4. **Move the row to Done** with the test's file and name; tell the sender on the bus where it is.

## Writing tests

- **Go** (unit): beside the code, in the repo's style: a comment naming who asked and when, invented data, a CONTROL
  that shows the check can fail. `app`, `core`, `mobile` link her rules' runtime:
  ```sh
  M=~/repo/nina-ai-dev/pascal/perotheia-packages/metis-lang; RT=$M/runtime/build
  export CGO_CFLAGS="-I$M/runtime/c" CGO_LDFLAGS="-L$RT -Wl,-rpath,$RT"
  go test ./app ./core && (cd mobile && go test ./...)
  ```
  (`metis_rt.h: No such file` = these not set.) `setup`, `chat`, `tasks`, `market`, `services/…` need nothing.
- **fake / phone**: `import { test, expect } from "./nina.mjs"`. State in a `beforeEach` (`panel.state.facts…`); a
  page (`nina.open()`, `nina.side("settings")`); act as the person does; assert what is shown and what her screens
  asked (`nina.panel.did("task_thinking")`; the phone's app: `nina.app.calls()`). Pages reach only the fake panel. A
  card's own markup: its shadow root (`page.locator("nina-models-card .m")` pierces it). Example: `tests/models.spec.mjs`.
- **live**: `import { test, expect, state, doAction } from "./live.mjs"`. Read her state; call only what changes
  nothing she keeps (a plugin's Test, a value saved as it is, a refusal) or put it back; `test.skip(cond, why)` when a
  plugin or sign-in is not there. `/api/do` answers `{error}` for a refusal; a plugin action's words are in
  `facts.settings.market.last` (JSON-quoted). Example: `tests/live/settings.spec.mjs`.
- **Pictures**: `tests/look.spec.mjs` compares cards to this machine's screenshots (0.1%). A change of look on
  purpose: look at `test-results/…-actual.png` against `-expected.png`, then `--update-snapshots` for that test and
  commit the new picture with the reason.
- Invented names, numbers and messages only; never a message to a real person. `fixtures/state.json` is public.

## Running on a host

```sh
cd nina-testing
git -C ../nina-kiosk pull --ff-only       # the fake serves ../nina-kiosk/ha-ui/www/nina (NINA_WWW): at the version under test
npm test                                  # fake + phone + voice, ~20 s
NINA_POCKET=…/nina-pocket npm test        # the app's own card from a nina-pocket checkout
npm run test:live                         # the host's running Nina (NINA_PANEL=http://host:8770 for another's)
```

A failure is reported with its output; a flaky one is repeated alone (`--repeat-each=5`) and said to be flaky,
never retried until green. An unexpected picture difference: a nina-kiosk checkout behind main is the usual cause.

## Rules

- No sound after 22:00 (the voice tests: `persona-testing`); test browsers run muted.
- Secrets (API keys, tokens, pairing keys) never in a test, a log, a case or chat.
- Commit to each repo's main after the suite passes (the maintainer: no PRs; self-check, then merge).
