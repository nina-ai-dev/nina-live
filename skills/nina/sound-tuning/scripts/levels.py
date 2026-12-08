#!/usr/bin/env python3
"""levels.py PANEL SECONDS [--timeline]: listen to her panel's event stream and say what her ears measured.

PANEL is her panel's address (http://127.0.0.1:8770 on the machine itself; a phone: adb forward tcp:18771 tcp:8770,
then http://127.0.0.1:18771). It only listens: play or say the test sounds yourself while it runs.
Prints: the wake word's best score per utterance (oww_peak), each utterance's level (vad_end level_db), the
microphone's level while nobody talks and while she talks (mic_level, speak_level: the phone app reports these),
and how often she ducked or was cut. --timeline also prints the barge-in events in order, in seconds.
"""
import json, sys, time, urllib.request

panel, secs = sys.argv[1].rstrip("/"), float(sys.argv[2])
timeline = "--timeline" in sys.argv
BARGE = ("first_audio", "vad_start", "vad_end", "vad_noise", "barge_in", "barge_duck", "barge_unduck",
         "barge_onset_ignored", "program_barge_onset", "cut", "heard", "reply_done")
peaks, levels, floor, speak, count, lines = [], [], [], [], {}, []
end = time.time() + secs
t0 = None
try:
    with urllib.request.urlopen(panel + "/api/events", timeout=secs + 5) as r:
        while time.time() < end:
            l = r.readline().decode("utf-8", "replace")
            if not l.startswith("data: {"):
                continue
            try:
                e = json.loads(l[6:])
            except ValueError:
                continue
            k = e.get("ev")
            count[k] = count.get(k, 0) + 1
            if k == "oww_peak":
                peaks.append(round(e.get("peak", 0), 2))
            elif k == "vad_end" and e.get("level_db") is not None:
                levels.append(round(e["level_db"], 1))
            elif k == "mic_level" and e.get("rms_db") is not None:
                floor.append(e["rms_db"])
            elif k == "speak_level":
                speak.append((e.get("rms_db"), e.get("max_db")))
            if timeline and k in BARGE:
                t = e.get("t")
                if t0 is None:
                    t0 = t
                f = {x: (e[x] if not isinstance(e[x], str) else e[x][:60])
                     for x in ("level_db", "rms_db", "voiced_s", "tentative", "text", "said", "why") if x in e}
                lines.append("%7.1f %-20s %s" % (((t - t0) / 1000) if t and t0 else 0, k, f))
except Exception as x:  # the stream ends with the timeout: what was heard so far is the result
    if not count:
        sys.exit("no events from %s: %s" % (panel, x))

def med(v):
    v = sorted(v)
    return v[len(v) // 2]

for l in lines:
    print(l)
print("wake scores (each utterance's best):", peaks or "none")
print("utterance levels, dBFS:", levels or "none")
if floor:
    print("microphone, nobody talking: median %.1f, loudest %.1f dBFS (n=%d)" % (med(floor), max(floor), len(floor)))
if speak:
    r = [s[0] for s in speak if s[0] is not None]
    print("microphone while she speaks (her echo after the canceller): median %.1f, loudest second %.1f, loudest frame %.1f dBFS"
          % (med(r), max(r), max(s[1] for s in speak if s[1] is not None)))
print("ducked %d, cut %d, onsets ignored %d, noise utterances %d" % (
    count.get("barge_duck", 0), count.get("cut", 0), count.get("barge_onset_ignored", 0), count.get("vad_noise", 0)))
