"""eval.py: each wake-word model on held-out clips. recall: its own name's positive_test clips;
cross: the other names' positive_test clips (should not wake); fp/h: openWakeWord's validation features
(~11 h of speech, music and noise) at threshold 0.5, a detection debounced over 2 s.
  $OWW_DIR/.venv/bin/python eval.py name...   (OWW_DIR: ~/work/oww)
"""
import glob, os, sys, random
import numpy as np, onnxruntime as ort, scipy.io.wavfile as wf
from openwakeword.model import Model
O = os.path.expanduser(os.environ.get("OWW_DIR", "~/work/oww"))  # openWakeWord checkout, its .venv and data/
names = sys.argv[1:]
val = np.load(os.path.join(O, "data/validation_set_features.npy"), mmap_mode="r")
def clips(n, k=200):
    fs = sorted(glob.glob(f"{O}/{n}/{n}/positive_test/*.wav")); random.Random(5).shuffle(fs); return fs[:k]
def score(m, key, f):
    sr, x = wf.read(f); x = np.concatenate([np.zeros(16000, np.int16), x, np.zeros(16000, np.int16)])
    m.reset(); best = 0
    for i in range(0, len(x) - 1279, 1280):
        best = max(best, m.predict(x[i:i + 1280])[key])
    return best
avail = [n for n in ["nina", "solenne", "juliette", "teodor", "silas", "elio", "starla"] if glob.glob(f"{O}/{n}/{n}/positive_test/*.wav")]
TH = [0.5, 0.6, 0.7, 0.8, 0.9, 0.95]
for n in names:
    path = f"{O}/{n}/{n}.onnx"
    m = Model(wakeword_models=[path], inference_framework="onnx"); key = list(m.models)[0]
    own = np.array([score(m, key, f) for f in clips(n)])
    oth = np.array([score(m, key, f) for o in avail if o != n for f in clips(o, 100)])
    s = ort.InferenceSession(path); inp = s.get_inputs()[0].name
    w = np.lib.stride_tricks.sliding_window_view(val, (16, 96))[:, 0]
    sc = np.array([s.run(None, {inp: np.ascontiguousarray(w[i:i + 1], dtype=np.float32)})[0].ravel()[0] for i in range(0, len(w), 2)])
    hours = len(val) * 0.08 / 3600
    row = []
    for t in TH:
        hits, last = 0, -99
        for i in np.flatnonzero(sc >= t):
            if i - last > 12: hits += 1
            last = i
        row.append(f"{t}: {np.mean(own >= t):.0%}/{hits / hours:.2f}/{int(np.sum(oth >= t))}")
    print(f"{n:9s} " + "  ".join(row), flush=True)
