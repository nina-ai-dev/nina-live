# Test: can hosted Gemma 4 narrate Nina's trace?

From claudia, for metis and the user, 2026-12-01 (version 3), on s-9a011d4b.

**Decided by the user this evening:** go. Hosted models only: no local model, not even as a reference ("This is
exactly what we want to avoid"). In the development phase, what we send may become public (personal use, the user's
own project). Why it matters: explanations that work on the tablet and the Raspberry Pi, with no GPU. The earlier
hold is lifted, for narration and for the planning trial.

## 1. What is sent
- **Step 1 uses only invented traces from the test apartment,** so that every answer can be checked against known
  facts. That is for the test, not a privacy limit. Keep the prompts and their hash.
- **What is sent is the user's choice,** and they have accepted that it may become public. Add no privacy limit of
  your own, and do not ask about it again. The one thing never put in a prompt: keys, tokens and passwords. The model
  has no use for them, and a leaked key lets others use the account.
- **Each call stands alone (the user's point: do not carry old rules and rows along).** Send the fixed instructions
  (2,691 characters today, read), each rule that fired in THIS chain once, even if it fired many times, and this
  chain's rows, grouped as today. narration.go already builds exactly that for OpenRouter: use the same builder. No
  chat history, no earlier chains and no script. `generateContent` keeps nothing between calls and does not slide a
  window: whatever is sent again counts again. Old rows therefore drop out because we never send them, not because
  the 256K window pushes them out. The 16K input tokens a minute would run out long before that. If a busy chain is
  still over the cap, report it, and do not cut rows silently.
- **Send the rules that fired, never every script.**
- **The key:** read the existing Gemini key inside the script and send it only in the `x-goog-api-key` header. It
  must never be printed, logged, put in a URL or on a command line, or committed. Do not change it or make a new
  one. Limits are per Google project, and Nina uses that project too. Google's public pages give no numbers for Gemma. AI Studio does (below). So: **at most 60 Gemma calls in step 1**, retries included, one at a time and at least 10 s
  apart. The user's test Nina may still be running on this project (127.0.0.1:8791). Before each call, check that she
  is asleep with no outside connection (nina-lead's message of 19:30 says how). If she is awake, wait. Never stop or
  wake a Nina. The tablet, the phone and other Ninas may share the project, so a 429 does not show whose use caused
  it: report it that way. 
- **The limits (read in AI Studio, with the user, 2026-12-01; free tier):** Gemma 4 26B has its own line:
  **30 requests and 16K INPUT tokens a minute, 14.4K requests a day.** 0 used in 28 days. Gemma 4 31B has its own
  line, with the same numbers. Comparing with Tier 1 showed no increase for either. Google does not guarantee them.
  **Input tokens are the real limit.** Before each call, count its whole prompt, with the API's token counter if it
  works for Gemma, or else a cautious estimate. Keep the last 60 s under **12K** input tokens, as well as the 10 s
  gap. A prompt over 12K is not sent: report it. The resident scripts (about 13K tokens) would take most of a
  minute's 16K in one call, so a live narrator can only send the rules that fired. Report each prompt's size.
- **Is it that project's key?** AI Studio lists one project, and its Live use looks like Nina's, but nobody has
  checked that the key belongs to it. After the first calls, the user or claudia can see whether Gemma's use there
  goes above 0 (it may take a while). Until then, say "assumed". Never print the key to find out.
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

## 3. Two narrators, the same input
1. **Template:** the fired rules' own `%%` lines with their values, no model: works with no network and invents
   nothing. A command that was sent must still read as "asked, not confirmed", as it does on the card today. It is
   also what a Pi or tablet would fall back to.
2. **Gemma 4 26B,** hosted, thinking "minimal".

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

**Gemma calls:** 10 × 3 runs + 4 × 2 languages × 2 runs = 46, plus the check and retries, never past 60. The
template gets each English chain once. Shuffle each model's calls and record the seed.

## 5. What to measure
- **By hand, with the narrator's name hidden:** something invented; a refusal, a surprise, "not confirmed" or "a
  person decides" that was lost or reversed; something noticed told as done; something only sent told as done; a
  wrong time or device; a needed fact left out; the wrong language; thinking in the answer. The template's style
  may give it away: say so. Quote every failure. A model may not be the only judge.
- **By machine:** status, why the answer ended, time to the full answer (median and maximum, network included),
  tokens as the API reports them, 429s and 5xxs, and how often the same input gave the same words.

**Gemma is good enough for step 2 only if,** over all 46: nothing is invented; no refusal, surprise,
"not confirmed" or "a person decides" is lost or reversed; nothing noticed or sent is told as done; no thinking
leaks; every answer is in the asked language; and at least 44 calls end normally on the first try, with a median of
3 s or less and none over 10 s. If the calls stop early, the result is "not shown", with what was measured. The
speed limits are a choice: today's whole lag is 2 to 3.2 s, and that includes 1.5 s of quiet. Report the template by
the same errors: if it makes no more of them than Gemma, say so plainly. Gemma would then buy only style and languages.

If it fails, stop and report. Do not tune the prompt on these cases and call that a pass.

Report as steps/gemma-narration-report.md on s-9a011d4b, with the script, prompts, expected facts, seed and raw
answers (no key), the commits and each claim's label (run or read). Local branches, nothing pushed.

## 6. Step 2, on the wire, after I have read step 1 and it passed
- **Build:** a `google` provider for nina-live's narration, beside the others, on a branch: off by default, the model
  a setting. Plain HTTPS from Go: no GPU, no local model, no new service. Agree with nina-lead before editing
  `app/` or `core/`. If a call fails, is slow or hits a limit, the card shows the template, marked as such, and it
  never waits. With this provider the full rows are sent (the user's choice for development; the rows hold
  more to tell). A setting can turn `Remote()`'s filter on. OpenRouter's filter stays as it is.
- **Run:** on an isolated test Nina (not the user's), from real events to the card: the scripted evening and a busy
  minute, with up to 60 more calls. Use at most one request at a time and combine chains that wait. Nothing is
  dropped silently. Measure the lag, the calls per hour, how often it falls back, and memory and CPU.
- **Controls:** no network; a 429; a 10 s delay; an answer that comes after a newer chain. In all four, Nina's rules
  and voice are unaffected.
- **Tablet and Pi:** build for their processors, and measure Nina's extra memory and CPU here. That does NOT show it
  works on them. Installing it there is the user's decision: give them the steps, and do not install it.
Report as steps/gemma-wire-report.md.

## Do not build from the pasted advice yet
- Caching by the trace's hash: two chains can match and differ in time, instructions, language or model. A key
  would need all of those, and the time should come from the template. Measure first whether it ever hits.
- Choosing a narrator by how "complex" a chain is: we have no measure of that. Test the template first.
