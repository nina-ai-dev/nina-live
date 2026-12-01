# Test: can hosted Gemma 4 narrate Nina's trace?

From claudia, for metis and the user, 2026-12-01, on s-9a011d4b. The user asked for a SIMPLE test. It decides
nothing about Nina's real home (point 1 says why). It changes no Nina code, config or default.

## 1. What may be sent
- **Only invented traces from the test apartment.** Nothing from a real home or a real log, and no name, message,
  calendar, list or location. Not even after `Remote()`: without the words, the rows still show when people are
  home, away or asleep. Google's terms (effective 2026-03-23) say not to send personal information to the unpaid
  service, and that people may read what is sent there. Print and read every prompt before the first call. Keep
  the prompts and their hash in the report.
- **Send the rules that fired, never every script.** Use that same input for all models.
- **The key:** read the existing Gemini key inside the script and send it only in the `x-goog-api-key` header. It
  must never be printed, logged, put in a URL or on a command line, or committed. Do not change it or make a new
  one. Limits are per Google project, and Nina uses that project too. Google lists no numbers for Gemma, and I
  could not confirm that its quota is separate. So: **at most 60 Gemma calls in total**, retries included, one at a
  time and at least 10 s apart, and only when the user says so (next point).
- **HOLD (2026-12-01, 19:31): make NO Gemma call yet, not even the check.** The user's own voice test is open, on a
  test Nina with the same project (127.0.0.1:8791). She is asleep, but can be woken at any moment. A check before
  each call cannot rule that out, and a shared limit could break the user's test. Start only after the user says
  the voice test is over, or says to go ahead anyway. An idle Nina, a quiet connection or another agent's word is
  not that. Then, before each call, check that she is asleep with no outside connection (nina-lead's message says
  how), and stop if that changes. Never stop or wake a Nina. The tablet, the phone and other Ninas may share the
  project too and are not checked, so a 429 does not show whose use caused it: report it that way, and not as
  Gemma's limit. Do now: the cases, prompts, expected facts and script, committed, and the template. gpt-oss waits
  too, so that the laptop is not loaded during the voice test.
- **On the first 429, stop all calls.** Record the status and the quota the error names (never the key or the
  project id), and do not retry that day. Retry a 5xx once, after 60 s, and count both calls. On 401, 403 or 404, stop
  and report. Do not switch to another model or to anything paid.

## 2. The model (gemma.ai, where Google's own Gemma docs now redirect)
- Id `gemma-4-26b-a4b-it`, with `generateContent` on the Gemini API, a system instruction, and
  `thinkingConfig: {thinkingLevel: "minimal"}` (documented as thinking off; "high" is on). Temperature 0.2, as the
  OpenRouter narrator has, and up to 512 output tokens. First, one harmless call to check the request is accepted.
  If a setting is refused, report that, and do not quietly drop it.
- The docs do not say whether thinking text comes back separately. Keep all parts raw, use only parts not marked as
  thought, and count thinking found in the answer as a failure. An answer cut short or blocked is a failure too.

## 3. Three narrators, the same input
1. **Template:** the fired rules' own `%%` lines with their values, no model: the cheapest, works offline, invents
   nothing. A command that was sent must still read as "asked, not confirmed", as it does on the card today.
2. **gpt-oss:20b, low,** local: today's choice. Same fired-rules prompt for this test, not the resident scripts.
3. **Gemma 4 26B,** hosted.

Use the narrator's current instructions and row marks (did, noticed, asked) unchanged, and the same trace text.
Change neither the prompt nor the cases after the first Gemma answer.

## 4. Cases, fixed and committed first
**Ten chains, in English:** a light; a night scene with many rows; a refusal; something already so; a command sent
but not confirmed; that device's surprise; a surprise from something heard; two requests close together; the home
acting by itself; a suggestion with its reason. Some may come from your rig's earlier test runs, if every row is from
the test apartment; say which are invented. Write down, before any call, the facts that must be said, those that may
be, and what would be wrong.

**Language:** the night scene, the refusal, the unconfirmed command and the suggestion, also in Romanian and
Japanese. Set the language as a plain setting in the prompt (its name or code). Never detect it from words. The
model page does not name Romanian ("35+ languages"), so do not assume it works. The template is English only here.
A model may check these answers first, but Romanian needs a person who speaks it. Give the user those answers to
read, and mark the Japanese "not read by a speaker" unless one does.

**Gemma calls:** 10 × 3 runs + 4 × 2 languages × 2 runs = 46, plus the check and retries, never past 60. gpt-oss gets
the same 46 (local). The template gets each English chain once. Shuffle each model's calls and record the seed.

## 5. What to measure
- **By hand, with the narrator's name hidden:** something invented; a refusal, a surprise, "not confirmed" or "a
  person decides" that was lost or reversed; something noticed told as done; something only sent told as done; a
  wrong time or device; a needed fact left out; the wrong language; thinking in the answer. The template's style
  may give it away: say so. Quote every failure. A model may not be the only judge.
- **By machine:** status, why the answer ended, time to the full answer (median and maximum, network included),
  tokens as the API reports them, 429s and 5xxs, and how often the same input gave the same words.

**Gemma is usable for demos and the test apartment only if,** over all 46: nothing is invented; no refusal, surprise,
"not confirmed" or "a person decides" is lost or reversed; nothing noticed or sent is told as done; no thinking
leaks; every answer is in the asked language; and at least 44 calls end normally on the first try, with a median of
3 s or less and none over 10 s. If the calls stop early, the result is "not shown", with what was measured. The
speed limits are a choice: today's whole lag is 2 to 3.2 s, and that includes 1.5 s of quiet. Report the template by
the same errors: if it makes no more of them than the models, say so plainly. A model would then buy only style.

Passing would NOT allow it in a real home, and the demo does not change either. Both need the user's decision on
Google's terms first. Report as steps/gemma-narration-report.md on s-9a011d4b, with the script, prompts, expected
facts, seed and raw answers (no key), the commits and each claim's label (run or read). Local branch, nothing pushed.

## Do not build from the pasted advice yet
- Caching by the trace's hash: two chains can match and differ in time, instructions, language or model. A key
  would need all of those, and the time should come from the template. Measure first whether it ever hits.
- Choosing a narrator by how "complex" a chain is: we have no measure of that. Test the template first.
