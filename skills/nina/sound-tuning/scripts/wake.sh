#!/bin/bash
# wake.sh PANEL FILE [VOLUME%] [TIMES]: play a wake phrase TIMES (8) from this machine's speakers and count how
# often she woke; she is put to sleep before each. PANEL as for levels.py. Not after 22:00, and tell the person.
# A synthetic voice is a lower bound: it is often quieter and stranger than a person (RHVoice: "Hey Neena.").
# SINK=NAME plays it from another output than the default, e.g. a monitor's HDMI speakers beside the machine: a
# source apart from her own speaker, as a person is, and the machine's own speakers stay hers (pactl list short sinks).
panel=${1%/}; file=$2; vol=${3:-}; n=${4:-8}; here=$(cd "$(dirname "$0")" && pwd); out=$(mktemp); sink=${SINK:-@DEFAULT_SINK@}
aw() { curl -s -m 3 "$panel/api/state" | python3 -c "import sys,json; print(json.load(sys.stdin)['status']['awake'])"; }
zz() { curl -s -m 5 -X POST "$panel/api/do" -d '{"action":"sleep"}' >/dev/null; }
[ -n "$vol" ] && { was=$(pactl get-sink-volume "$sink" | grep -o '[0-9]*%' | head -1); pactl set-sink-volume "$sink" "$vol%"; }
python3 "$here/levels.py" "$panel" $((n * 10 + 6)) > "$out" & zz; sleep 3; woke=0
for i in $(seq 1 "$n"); do paplay -d "$sink" "$file"; sleep 3; if [ "$(aw)" = True ]; then woke=$((woke + 1)); sleep 3; zz; sleep 3; fi; done
[ -n "$vol" ] && pactl set-sink-volume "$sink" "$was"
wait; echo "$file: woke $woke of $n"; cat "$out"; rm -f "$out"
