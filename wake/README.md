# Nina's wake word

- `nina.onnx`: Nina's own openWakeWord classifier, trained 2026-11-26 with openWakeWord's train.py on clips of
  Paradee's four voices (`training/`: gen_clips.py, nina.yml). On the night's tests: the person's tries recorded on
  pero 5 of 5 (through the echo canceller), 1 false wake in 10.7 h of openWakeWord's validation audio at threshold 0.5.
  It runs on openWakeWord's shared models (melspectrogram.onnx, embedding_model.onnx: v0.5.1, Apache-2.0), which stay
  with fsttm-live's `models/oww`: a wake word's folder is those two and this one (`dialog.wake.engine: oww`, `model:`
  the folder, `word:` this file).
- `kws-keywords.txt`: her name's spellings for sherpa-onnx's keyword spotter (`dialog.wake.keywords`).

They were fsttm-live's (`models/oww/nina.onnx`, `testdata/kws-keywords.txt`, `scripts/wakeword`) until 2026-12-15
(fsttm-live-generic): fsttm-live is a voice of any name, these are hers. nina-pocket's build and
`scripts/harness/office.sh` take them from here.

Tried and kept out (2026-11-26): 200,000 steps with a 64-wide layer learned the four voices (9 of 10 synthetic names) and
lost the person (4 of 5) and the quiet (7 false wakes an hour): more voices would be the way to a better model, not more
training on these.
