#!/usr/bin/env bash
# Reruns the ontology abstraction's checks (illustrative LLP, nothing deployed).  METISC=… check/onto.sh > check/onto-results.txt
set -u
here=$(cd "$(dirname "$0")" && pwd); src="$here/../llp/onto"
METISC=${METISC:-$HOME/repo/pascal-main/perotheia-packages/metis-lang/src/metisc}
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
cp -r "$src" "$tmp/o"; cd "$tmp/o"
echo "== build the composition"; "$METISC" build . 2>&1 | grep -vE '^member|^wrote' | sed 's/v-[0-9a-f]*/v-…/'
run(){ m=$1; name=$2; shift 2; cp $m/$m.llp $m/case.llp; for a in "$@"; do echo "#init $a 1" >> $m/case.llp; done
  printf '#steps 6\n#seeds 3\n' >> $m/case.llp; echo "== $m: $name"; "$METISC" --run $m/case.llp | grep -E '^(T 1|F 1)'; rm $m/case.llp; }
run coffee "the owner asks, a reading confirms" "propose(brew,cup1)" "acting(owner)" "brewed(machine)"
run coffee "the owner asks, no reading yet" "propose(brew,cup1)" "acting(owner)"
run coffee "the owner asks, no reading in time" "propose(brew,cup1)" "acting(owner)" "timed_out(machine)"
run coffee "a visitor asks" "propose(brew,cup1)" "acting(visitor)"
run coffee "asked by voice, through the director's kind" "ask_coffee" "cmd_brew(cup2)" "acting(agent)" "brewed(machine)"
run initiative "someone comes home" "came_home" "welcome(brew,cup1)"
neg(){ echo "== refused: $1"; "$METISC" build . 2>&1 | grep -E '^error' | cut -c1-200; }
cp -r "$tmp/o" "$tmp/n1"; cd "$tmp/n1"
sed -i 's/^include "..\/onto\/action.llp"\.//; s/^namespace coffee produce (dyn)\./namespace coffee produce (dyn).\nnamespace onto_action produce (dyn).\npred propose(act, thing) : onto_action.\npred settled(act, thing) : onto_action.\npred declined(act, thing) : onto_action./' coffee/coffee.llp
neg "a domain that declares the shared vocabulary itself"
cp -r "$tmp/o" "$tmp/n2"; cd "$tmp/n2"
sed -i 's/^pred came_home : initiative\./pred came_home : initiative.\npred cup_coffee(thing) : initiative./; s/  %% {A} on {T} is done\./  %% I peek at the cup.\n  peek [dyn] : $cup_coffee(T) * settled(A, T) -o thanks(A, T).\n  %% {A} on {T} is done./' initiative/initiative.llp
sed -i 's/declined: in}/declined: in, cup_coffee: in}/' initiative/domain.yaml
neg "a persona member that reads a domain's private state"
cp -r "$tmp/o" "$tmp/n3"; cd "$tmp/n3"; sed -i '/^handles(coffee, propose)\./d' director/director.llp
neg "a director whose routing table disagrees with the interfaces"
cd "$here/../llp/limits"; echo "== limits/bridge.llp"; "$METISC" --run bridge.llp | grep '^Q'
