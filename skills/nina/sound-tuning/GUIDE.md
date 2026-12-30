
# Tuning what Nina hears

_When:_ Measure and tune what Nina hears on one machine — the room's noise floor, her own voice coming back through the echo canceller, a person's voice over hers, the wake word's hit rate, and barge-in (she ducks, then stops) — and set audio.min_level, audio.barge_level and the wake threshold from the numbers. For a phone or tablet running Nina Pocket (over adb) and for a desktop or Pi (PulseAudio). Use when she does not stop when spoken over, wakes by herself or not at all, answers her own voice or the radio, after changing a microphone, speaker, canceller or the app's microphone code, or when setting up a new machine's sound.

Everything is decided by four levels at **her** microphone, after its echo canceller, in dBFS:

| level | what | Pixel 7 (2026-12-07) | Pascal's laptop (2026-11-26) |
|---|---|---|---|
| floor | a quiet room | −65 | −78 |
| her echo | her own voice coming back | −78 median, −71 at most | −74 median, −56 at most; 2026-12-08: −83 median, bursts to −23, −20 in her first ½ s |
| the person | a voice at arm's length, over hers | −29 … −13 | — |
| program | a book or radio the canceller has no reference for | −36 … −40 (plain mic), −83 (cancelling mic) | — |

Two settings sit between them (the dialogue config's `audio:`; on a phone nina-live `mobile/android.yaml`):

- `min_level`: above the floor and her echo's median, below the quietest person. Quieter "voices" are not a person.
- `barge_level`: above her echo's **loudest**, below the person. A voice this loud over hers is the person: she ducks
  at once (−12 dB) and stops when words arrive. Only used where there is no reference channel (`ref: -1`); with one,
  `barge_margin` compares against the reference instead. **Not set means not armed**: she talks on (the Pixel, before).

A gap of less than about 6 dB between her loudest echo and the quietest person cannot be tuned: fix the sound path
first (her output level `audio.level`, the canceller, the distance between speaker and microphone).

## Rules

- **No test sound after 22:00**, and say before you play anything. Measuring a quiet room and reading events is silent.
- Restore what you change: speaker volume, the phone's media volume, Bluetooth, her sleep.
- A synthetic voice is a lower bound, not a verdict: it reaches the microphone quieter than a person and the wake
  word hears it less well. End every tuning with the person saying the phrases themselves.
- Never unlock a phone or type its PIN; ask the person to leave it unlocked on the screen wanted.
- One change at a time, the same phrase 8 times, before and after. Write the measured numbers and the date into the
  config comment beside the value (as the existing ones do).

## The events

Her panel's stream (`/api/events`) carries the measurements; `scripts/levels.py PANEL SECONDS [--timeline]` listens and
summarises. The panel is `http://127.0.0.1:8770` on the machine; a phone: `adb -s SERIAL forward tcp:18771 tcp:8770`.

| event | what it tells |
|---|---|
| `mic_level` (phone) | the microphone each second while nobody talks: the floor |
| `speak_level` (phone) | the microphone each second while she speaks: her echo, `rms_db` and `max_db` |
| `vad_end` `level_db` | one utterance's level: the person, or whatever opened it |
| `vad_noise` | an utterance the voice detector (`audio.confirm`) threw away |
| `oww_peak` | the wake word's best score in that utterance; compare with `wake.threshold` |
| `barge_duck`, `barge_unduck`, `barge_onset_ignored`, `cut` | barge-in: ducked at the onset, released, an onset too quiet, her words stopped |

On a desktop or Pi `mic_level` and `speak_level` do not exist: `scripts/floor.sh [SOURCE] [SECONDS]` records the same
source she listens to (default `nina_ec_source`) and prints median, quietest and loudest 100 ms. Run it in a quiet
room (floor), while she speaks a long answer (her echo), while the person talks (the person).

## The steps

1. **Is she listening at all.** On her screen the microphone and voice switches are on (`/api/state` `prefs.mic`,
   `prefs.voice`: Pascal, 2026-12-08, the mic was off, and nothing she "heard" was logged); `status.hearing` moves in
   `/api/state` when someone talks. On a phone, logcat `fsttm` says which microphone source the app opened.
2. **Floor.** Phone: `levels.py PANEL 20` in a quiet room, read "nobody talking". Machine: `floor.sh`. Check first
   that nothing else is playing: `pactl list short sink-inputs`. Sound played to the speakers directly, not through
   `nina_ec_sink`, is not in the canceller's reference and arrives at full level (Pascal, 2026-12-07: −45 median,
   −24 at most at `nina_ec_source` while the person's own player ran; the quietest 100 ms still −81).
3. **Her echo.** Ask for a long answer by typing (silent for the room except her): `POST /api/do
   {"action":"type","arg":"Count slowly from one to thirty."}`; read `speak_level` (phone) or `floor.sh` (machine)
   while she speaks. Note the median and the loudest.
4. **The person over her.** The same long answer; someone talks over it at normal distance, then quietly, then from
   across the room. Read `vad_end level_db`. A phrase played from another speaker gives a repeatable number but
   not the person's.
5. **Set** `min_level` and `barge_level` between the numbers, restart her (a phone: rebuild the app, the yaml is
   compiled in), and **prove barge-in**: `levels.py PANEL 40 --timeline`, ask for the long answer, interrupt 6 s in
   with a real sentence ("Nina, stop, what time is it"). Expected: `barge_duck` within a few hundred ms of the voice,
   `cut` when the words arrive, her next reply about the interruption. Short leading words ("Stop. Stop.") are
   lost before the cut: say a sentence.
6. **Wake word.** `scripts/wake.sh PANEL phrase.wav [VOLUME%]` plays a phrase 8 times with her asleep and counts.
   On a desktop, play it from another speaker than hers: `SINK=<a sink from pactl list short sinks> wake.sh …` (Pascal:
   the HDMI monitor's speakers 30 cm from the laptop, at their normal volume). An HDMI sink asleep swallows the first
   play: `pactl suspend-sink SINK 0` first, and check the sink's own monitor source shows the sound.
   Make phrases with `echo "Hey Neena." | RHVoice-test -p slt -o hey-nina.wav` (spelled so: "Nina" is read
   "Naina"). Read the `oww_peak` scores against the threshold: scores just under it mean lower the threshold or
   raise the level; no `oww_peak` at all means the utterance never opened (too quiet for `min_level`, or thrown
   away as `vad_noise`). Then count false wakes: an hour of the room's usual sound with her asleep.
7. **A phone in the background.** Repeat 6 from the home screen with "Running in the background" and "Listening in
   the background" on, then over a playing book. Then the person, by voice.

## What was found (so the next tuning starts here)

- **Android's noise suppressor on the plain microphone ruins the wake word**: scores erratic with it, 0.9 every
  time without (nina-pocket `runMic`: no NoiseSuppressor on VOICE_RECOGNITION).
- Microphone sources: VOICE_COMMUNICATION brings the system's canceller (her echo −78, a book −83); VOICE_RECOGNITION
  is plain (a book −36 … −40); a second AudioRecord beside an active call stream is only truly plain as UNPROCESSED.
- "Hey Nina" from a speaker reaching the phone at −40 dBFS woke her 7–8 of 8 from the home screen; at −49, 2 of 8;
  below that the utterance never opens.
- The wake word **over a playing book** is open: 1–2 of 8 with the canceller, 0 of 8 plain, with a test voice no
  louder than the book. Needs a person's voice before any redesign.
- A bare "Nina" needs the voiced-length rules in fsttm-live's dialogue engine (`named`, `phantomName`): a short
  name the wake word confirmed is taken.
- The array on a Pi (ReSpeaker, with a reference channel) is tuned differently: fsttm-live `scripts/calib/README.md`
  (firmware AGC off, her level `audio.level` −36 dBFS at a 1 m bubble, the duck 10 dB under her voice).

- **Pascal (2026-12-08):** a synthetic "Hey Nina" from the HDMI monitor at its normal volume reached her microphone at
  −46 dBFS and was thrown away as `vad_noise`: test the wake word with the person's voice there. Her canceller leaves
  her echo at −83 median, but her first half second of each reply leaks (up to −20): those onsets are ignored
  (`barge_onset_ignored`) and her own words come back as `echo`, dropped.
- **The laptop's own speaker is no judge of wake words (2026-12-30, the car's bench Pi, ReSpeaker array).** Names
  played from it woke her about 1 in 4 ("Nina." alone 1/4, "Nina, …" 1/4, only one of four test voices ever), while a
  person in the room woke her at once. One take recorded both ends: the stream left PulseAudio whole (its monitor
  scored 0.96 and the spotter hit), and all four raw microphones, before any of the array's processing, scored
  0.02–0.17 with no hit. The speaker loses ~10 dB of the voice's fundamental (80–250 Hz), but that loss, and a room
  of RT60 0.5 s on top, applied to clean clips still wake her 11–12 of 12. So the cause in that path (its own speaker
  processing, distortion, placement) is not established. The noon "Stop." count there (2 of 8) came through the same
  speaker: it says nothing of her either. Judge wake and stop words with a real voice or a proper speaker near the
  array, and keep any recording until the analysis is finished.
- **"Her last words are cut"**: read the log before changing anything. `reply_done.said` whole and a recording of the
  speakers (`parec -d <sink>.monitor`) that fades out means the end was played; a `cut` with `heard_s` < `written_s`
  stopped her. Of Pascal's 37 cuts in a week, 32 played nothing (`heard_s` 0); the audible ones were barge-ins, one of
  them her own echo ("Okay.") above `barge_level` −52 a second before her end: raise `barge_level` only with the
  person's level measured (step 4).

## Where the values live

| machine | file | restart |
|---|---|---|
| desktop, Pi | the dialogue config named by `dialogue:` in her `nina.yaml` (`~/.config/nina/dialogue.yaml` with the nina-ui package, section `audio:` and `wake:`) | `systemctl --user restart nina` |
| phone, tablet | nina-live `mobile/android.yaml` (`audio:`), the app's microphone code nina-pocket `MainActivity.runMic` | rebuild and install the app (`nina-pocket/build.sh arm64`) |

The 32-bit tablet build has no wake word and no canceller by decision: do not tune those there.
