#!/usr/bin/env python3
"""A design check, not runtime code: can "what can be done with X now, and what stops it" be read from a package's
ground rules alone?  It reads `metisc --wire <package>.llp` (each ground event: what it consumes, produces, reads),
adds one command atom to a state and lists the events that could take it, and what each of the others lacks.

    metisc --wire air.llp > air.wire
    can.py air.wire                         # every state of one unit x every verb: how many events take the command
    can.py air.wire u2 "power(off,u2) stopped(u2) normal_mode(u2) heater_off(u2) winter_off(u2) unit_ok(u2)"
"""
import itertools, re, sys
from collections import Counter


def load(path):
    evs = []
    for line in open(path):
        if not line.startswith("E "):
            continue
        head, *secs = line.strip().split(" ; ")
        ev = {"name": head.split(" ", 4)[4], "c": {}, "o": {}, "p": {}}
        for s in secs:
            k, *toks = s.split()
            if k in ev:
                ev[k] = {a: int(n) for a, n in zip(toks[::2], toks[1::2])}
        evs.append(ev)
    return evs


def settle(evs, state, cmd):
    """The events that consume CMD: (enabled, [(event, missing atoms)] for the others, nearest first)."""
    st = Counter(state)
    st[cmd] += 1
    ready, short = [], []
    for e in evs:
        if cmd not in e["c"]:
            continue
        miss = sorted(a for a in {**e["c"], **e["p"]} if st[a] < e["c"].get(a, 0) and a in e["c"] or a in e["p"] and st[a] < e["p"][a])
        (short.append((e, miss)) if miss else ready.append(e))
    return ready, sorted(short, key=lambda x: (len(x[1]), x[0]["name"]))


def outcome(e):
    return next((a for a in e["o"] if re.match(r"(done|refused|said|ok|no)\b", a)), "?")


# one exhaustive sweep per package: the host's exclusive families over one role, and the commands about it
SWEEPS = {
    "air": ("u2", [["power(off,{})", "power(unconfirmed,{})", "power(on,{})", None], ["running({})", "stopped({})"],
                   ["normal_mode({})", "night_mode({})", "boost_mode({})"], ["heater_on({})", "heater_off({})"],
                   ["winter_on({})", "winter_off({})"], ["unit_ok({})", "unit_missing({})"]],
            [f"cmd_{v}({{}})" for v in "air_on air_off air_night air_boost air_normal heater_on heater_off winter_on winter_off".split()],
            # the host's likeliest power agrees with a sure level
            lambda st: ("power(off" in st and "running(" in st) or ("power(on" in st and "stopped(" in st)),
    "lights": ("l8", [["light_lit({})", "light_dark({})"], ["light_ok({})", "light_missing({})"]], ["cmd_light_on({})", "cmd_light_off({})"],
               lambda st: False),
    "comfort": ("r2", [["chill(not_cold,{})", "chill(maybe_cold,{})", "chill(cold,{})", None],
                       ["heat(not_warm,{})", "heat(maybe_warm,{})", "heat(warm,{})", None],
                       ["damp(dry,{})", "damp(maybe_humid,{})", "damp(humid,{})", "humidity_unknown({})"], ["untracked({})", None]], ["cmd_comfort({})"],
                # one thermometer gives both chill and heat, or neither (then untracked); never cold and warm at once
                lambda st: ("chill(" in st) != ("heat(" in st) or ("chill(" in st) == ("untracked(" in st)
                or ("cold," in st and "not_cold" not in st and "warm," in st and "not_warm" not in st)),
    # the sketch: each input against each state of a slot (make on a taken slot: the host allocates free slots only)
    "promise_kept": ("p1", [["open_slot({})", "pending({},courier)", "late({},courier)"]],
                     ["make({},courier)", "due({})", "evidence({},reading)", "evidence({},receipt)", "evidence({},word)", "released({})"],
                     lambda st: False),
}


def one(evs, u, state, verbs):
    for v in verbs:
        ready, short = settle(evs, state, v.format(u))
        if ready:
            print(f"{v.format(u):22}", " | ".join(f"{outcome(e)} by {e['name'].split('[')[0]}" for e in ready))
        else:
            print(f"{v.format(u):22} NOTHING TAKES IT; nearest:", short[0][0]["name"].split("[")[0], "lacks", ", ".join(short[0][1]))
        done = [(e, m) for e, m in short if outcome(e).startswith("done")]
        if ready and not outcome(ready[0]).startswith("done") and done:
            print(" " * 23 + "to be done, " + done[0][0]["name"].split("[")[0] + " lacks: " + ", ".join(done[0][1]))


def main():
    evs = load(sys.argv[1])
    pkg = re.search(r"catalog (\w+)", open(sys.argv[1]).readline()).group(1)
    role, families, verbs, impossible = SWEEPS[pkg]
    if len(sys.argv) > 3:
        one(evs, sys.argv[2], sys.argv[3].split(), verbs)
        return
    tally, gaps = Counter(), {}
    for pick in itertools.product(*families):
        state = [a.format(role) for a in pick if a]
        if impossible(" ".join(state)):
            continue
        for v in verbs:
            n = len(settle(evs, state, v.format(role))[0])
            tally[min(n, 2)] += 1
            if n != 1:
                gaps.setdefault((n, v), []).append(" ".join(state))
    print(f"{pkg}: {sum(tally.values())} (state, command) pairs: one event takes it in {tally[1]}, none in {tally[0]}, several in {tally[2]}")
    if pkg == "air":
        level = lambda st: "power(" in st
        for name, sel in (("power level known, unit answering", lambda st: level(st) and "unit_ok" in st),
                          ("power level known, unit not answering", lambda st: level(st) and "unit_missing" in st),
                          ("no power level (the world has no reading yet)", lambda st: not level(st))):
            print(f"  none, {name}: {sum(sel(st) for k, v in gaps.items() for st in v)}")
    for (n, v), sts in sorted(gaps.items()):
        print(f"  {'none' if n == 0 else n} for {v.format(role)}: {len(sts)}, e.g. {sts[0]}")


if __name__ == "__main__":
    main()
