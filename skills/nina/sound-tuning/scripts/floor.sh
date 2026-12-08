#!/bin/bash
# floor.sh [SOURCE] [SECONDS]: the level at one of this machine's PulseAudio/PipeWire microphones, without a sound.
# SOURCE: as in her dialogue config's audio.device without "pulse:" (default nina_ec_source, her echo-cancelled
# microphone). Prints the median, the quietest and the loudest 100 ms, in dBFS: in a quiet room, the floor; while she
# speaks, her echo; while you speak, you. The numbers audio.min_level and audio.barge_level are set between.
src=${1:-nina_ec_source}; secs=${2:-10}
timeout "$secs" parec -d "$src" --format=s16le --rate=16000 --channels=1 2>/dev/null | python3 -c '
import sys, math, array
w = []
while True:
    b = sys.stdin.buffer.read(3200)
    if len(b) < 3200: break
    a = array.array("h", b)
    w.append(10 * math.log10(max(sum(x * x for x in a) / len(a), 1) / 32768.0 ** 2))
if not w: sys.exit("nothing recorded: is the source name right? (pactl list short sources)")
w.sort()
print("%s: median %.1f, quietest %.1f, loudest %.1f dBFS over %.0f s" % (sys.argv[1], w[len(w)//2], w[0], w[-1], len(w) / 10))
' "$src"
