#!/usr/bin/env bash
# Reruns the design checks (nothing here runs in Nina): the LLP limits, the promise sketch, and can.py over the ground
# rules of the packages in DOMAINS, copied to a temporary folder.   METISC=… DOMAINS=… check/run.sh > check/results.txt
set -u
here=$(cd "$(dirname "$0")" && pwd)
METISC=${METISC:-$HOME/repo/pascal-main/perotheia-packages/metis-lang/src/metisc}
DOMAINS=${DOMAINS:-$HOME/repo/pascal-main/nina-ha-plugin/domains}
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
cd "$here/../llp"
for f in limits/*.llp; do echo "== $f"; "$METISC" --diagnostics "$f" 2>&1 | grep -E '^(error|lex|parse)|->' | head -4; done
echo "== limits/taxonomy.llp, run"; "$METISC" --run limits/taxonomy.llp | grep '^Q'
for c in late word kept; do echo "== promise_$c.llp"; "$METISC" --diagnostics promise_$c.llp; "$METISC" --run promise_$c.llp | grep -E '^Q|^T 1'; done
cp promise_kept.llp promise_domain.llp "$tmp/"
sed -i 's/-o open_slot(P) \* kept(P, D)\./-o kept(P, D)./' "$tmp/promise_domain.llp"
echo "== promise_kept.llp, with a keep that forgets to free its slot"; "$METISC" --diagnostics "$tmp/promise_kept.llp" | grep '^error' | sed "s#$tmp/##"
"$METISC" --wire promise_kept.llp > "$tmp/promise.wire"
for p in air lights comfort shared iface; do cp -rL "$DOMAINS/$p" "$tmp/$p"; done
for p in air lights comfort; do (cd "$tmp/$p" && "$METISC" --wire $p.llp > "$tmp/$p.wire"); done
echo "== can.py, every state"; for p in air lights comfort promise; do python3 -I "$here/can.py" "$tmp/$p.wire"; done
echo "== can.py, u2 stopped"; python3 -I "$here/can.py" "$tmp/air.wire" u2 "power(off,u2) stopped(u2) normal_mode(u2) heater_off(u2) winter_off(u2) unit_ok(u2)"
echo "== can.py, u2 believed on, not answering"; python3 -I "$here/can.py" "$tmp/air.wire" u2 "power(on,u2) running(u2) normal_mode(u2) heater_off(u2) winter_off(u2) unit_missing(u2)"
echo "== can.py, r2 humid, neither cold nor warm"; python3 -I "$here/can.py" "$tmp/comfort.wire" r2 "chill(not_cold,r2) heat(not_warm,r2) damp(humid,r2)"
