#!/usr/bin/env python3
"""Writes the first, minimal set of trace scripts for the ontology in nina-narratives (ontology/<domain>/sim/*.repl)
from the cases below, and checks that each gives what its author expected. Run once; after that the scripts and their
recorded .out files are the tests (ontology/pysim.py), to be extended by hand.

    METISC=… check/make_traces.py ~/repo/redesign/ontology/nina-narratives/ontology
"""
import os, re, subprocess, sys
from collections import Counter

METISC = os.environ.get("METISC", os.path.expanduser("~/repo/perotheia-packages/metis-lang/src/metisc"))
MEMORY, INSIDE = ("going(", "awaits("), ("want(", "want_from(")
B = lambda *a: list(a)


def beat(world, state):
    src = open(world).read()
    p = os.path.join(os.path.dirname(world), "beat_case.llp")
    open(p, "w").write(src + "".join(f"#init {a} {n}\n" for a, n in state.items()) + "#steps 40\n#seeds 1\n")
    out = subprocess.run([METISC, "--run", p], capture_output=True, text=True).stdout
    os.remove(p)
    line = re.search(r"^F 1 \S+ ?(.*)$", out, re.M).group(1)
    return Counter({k: int(v) for k, v in (x.rsplit(":", 1) for x in line.split())})


def write(folder, i, name, beats, want):
    world, state, lines = os.path.join(folder, "world.llp"), Counter(), [f"% {name}"]
    for j, inits in enumerate(beats):
        if j:
            lines.append("% the host takes back what the last beat left (all but what the ontology keeps)")
            lines += [f"retract {a} {n}" for a, n in sorted(state.items()) if not a.startswith(MEMORY)]
            state = Counter({a: n for a, n in state.items() if a.startswith(MEMORY)})
        lines += [f"assert {a}" for a in inits] + ["run 40"]
        before = state + Counter(inits)
        state = beat(world, before)
    new = sorted(a for a in state - before if not a.startswith(MEMORY + INSIDE))
    lines.append("state")
    slug = re.sub(r"[^a-z0-9]+", "-", name.lower()).strip("-")[:38].strip("-")
    open(os.path.join(folder, f"{i:02d}-{slug}.repl"), "w").write("\n".join(lines) + "\n")
    ok = new == sorted(want)
    print(f"  {'ok  ' if ok else 'DIFF'} {name:60}{', '.join(new) or '-'}" + ("" if ok else f"\n       expected: {', '.join(sorted(want)) or '-'}"))
    return ok


CASES = {
    "qualities": [
        ("humid here: a question", [B("became(humidity,here,high)")], ["why(humidity,high)"]),
        ("NOTHING: loud here (nobody asks why by itself)", [B("became(noise,here,high)")], []),
        ("NOTHING: humid outside", [B("became(humidity,outside,high)")], []),
    ],
    "evidence": [
        ("a sensor and the forecast disagree: the sensor stands", [B("differ(sensed,forecast)")], ["stands(sensed)", "overruled(forecast)"]),
        ("the same, named the other way round", [B("differ(forecast,sensed)")], ["stands(sensed)", "overruled(forecast)"]),
        ("an inference and a report disagree: unsure", [B("differ(inferred,reported)")], ["unsure(inferred,reported)"]),
        ("a habit against anything loses", [B("differ(assumed,inferred)")], ["stands(inferred)", "overruled(assumed)"]),
    ],
    "activity": [
        ("what it waited on is over: go on", [B("noted(begin,cooking)"), B("started_for(cooking)"), B("over_for(cooking)")], ["idea(resume,cooking)"]),
        ("NOTHING: something is over that nobody waits on", [B("noted(begin,cooking)"), B("over_for(cooking)")], []),
        ("NOTHING: the wait was dropped", [B("noted(begin,cooking)"), B("started_for(cooking)"), B("dropped_for(cooking)"), B("over_for(cooking)")], []),
        ("the cooking ends: a meal usually follows", [B("noted(begin,cooking)"), B("noted(end,cooking)")], ["next_up(meal)"]),
        ("the music ends: nothing usually follows", [B("noted(begin,music)"), B("noted(end,music)")], ["ended(music)"]),
        ("NOTHING: a supply does not go on", [B("noted(begin,food)")], []),
        ("two begin, one ends: one still goes on", [B("noted(begin,cooking)"), B("noted(begin,cooking)"), B("noted(end,cooking)")], ["next_up(meal)"]),
        ("cooking is coming, food is short", [B("short(food)", "coming(cooking)")], ["idea(add,food)", "wanted_for(food,cooking)"]),
        ("NOTHING: food is short, nothing is coming", [B("short(food)")], []),
        ("NOTHING: cleaner is short, cooking is coming", [B("short(cleaner)", "coming(cooking)")], []),
    ],
    "influence": [
        ("humid, cooking here", [B("why(humidity,high)", "at(cooking,here)")], ["cause(humidity,high,cooking,here)"]),
        ("humid, cooking here and rain outside: both", [B("why(humidity,high)", "at(cooking,here)", "at(rain,outside)", "level_is(humidity,outside,high)")],
         ["cause(humidity,high,cooking,here)", "cause(humidity,high,rain,outside)", "carried(humidity,high,outside)"]),
        ("cold, frost outside", [B("why(temperature,low)", "at(frost,outside)")], ["cause(temperature,low,frost,outside)"]),
        ("two causes here: both are named", [B("why(humidity,high)", "at(cooking,here)", "at(washing,here)")], ["cause(humidity,high,cooking,here)", "cause(humidity,high,washing,here)"]),
        ("NOTHING: humid, nothing known", [B("why(humidity,high)")], []),
        ("NOTHING: humid, cooking next door (it does not travel)", [B("why(humidity,high)", "at(cooking,beside)")], []),
        ("NOTHING: warm, frost outside", [B("why(temperature,high)", "at(frost,outside)", "level_is(temperature,outside,low)")], []),
        ("rest here, music next door", [B("joined(rest,music,beside)")], ["cause(noise,high,music,beside)"]),
        ("viewing here, sunshine outside", [B("joined(viewing,sunshine,outside)")], ["cause(light,high,sunshine,outside)"]),
        ("NOTHING: rest here, cooking here", [B("joined(rest,cooking,here)")], []),
        ("a storm is foretold, somebody sleeps", [B("ahead(storm,outside)", "at(sleep,here)")], ["foreseen(sleep,storm,noise,high)"]),
        ("NOTHING: rain is foretold, somebody sleeps", [B("ahead(rain,outside)", "at(sleep,here)")], []),
        ("a second look: washing where a meeting goes on", [B("weigh(begin,washing)", "at(meeting,here)")], ["doubt(begin,washing)", "because(washing,noise,high)"]),
        ("a second look: washing at night", [B("weigh(begin,washing)", "part(night)")], ["doubt(begin,washing)", "because(washing,noise,high)"]),
        ("NOTHING: a second look: washing by day, cooking going on", [B("weigh(begin,washing)", "part(day)", "at(cooking,here)")], []),
        ("NOTHING: a second look: ending the washing at night", [B("weigh(end,washing)", "part(night)")], []),
    ],
    "remedy": [
        ("humid, cooking here, outside not known", [B("why(humidity,high)", "at(cooking,here)")],
         ["cause(humidity,high,cooking,here)", "idea(begin,dehumidifying)", "because(cooking,humidity,high)"]),
        ("humid, cooking here, dry outside: airing helps too", [B("why(humidity,high)", "at(cooking,here)", "level_is(humidity,outside,low)")],
         ["cause(humidity,high,cooking,here)", "idea(begin,dehumidifying)", "idea(begin,airing)", "because(cooking,humidity,high)"]),
        ("humid, cooking here, rain outside: airing does not help", [B("why(humidity,high)", "at(cooking,here)", "at(rain,outside)", "level_is(humidity,outside,high)")],
         ["cause(humidity,high,cooking,here)", "cause(humidity,high,rain,outside)", "carried(humidity,high,outside)", "idea(begin,dehumidifying)",
          "because(cooking,humidity,high)", "because(rain,humidity,high)", "because_from(outside,humidity,high)"]),
        ("cold, frost outside: heat, and shut", [B("why(temperature,low)", "at(frost,outside)")],
         ["cause(temperature,low,frost,outside)", "idea(begin,heating)", "idea(shut,opening)", "because(frost,temperature,low)"]),
        ("rest here, music next door: lower it, or shut", [B("joined(rest,music,beside)")],
         ["cause(noise,high,music,beside)", "idea(lower,music)", "idea(shut,opening)", "because(music,noise,high)"]),
        ("viewing here, sunshine outside: shade", [B("joined(viewing,sunshine,outside)")], ["cause(light,high,sunshine,outside)", "idea(begin,shading)", "because(sunshine,light,high)"]),
        ("everybody leaves the cooking: pause it", [B("became(presence,here,low)", "at(cooking,here)")], ["idea(pause,cooking)", "because(cooking,presence,low)"]),
        ("NOTHING: everybody leaves the music", [B("became(presence,here,low)", "at(music,here)")], []),
    ],
    "agency": [
        ("a guest turns the music up", [B("asked(raise,music)", "asker(guest)")], ["go(raise,music)"]),
        ("a guest adds to a list", [B("asked(add,food)", "asker(guest)")], ["turned_away(add,food)"]),
        ("the owner ends the cooking: held for a second look", [B("asked(end,cooking)", "asker(owner)")], ["held(end,cooking)", "weigh(end,cooking)"]),
        ("NOTHING: nobody begins rain", [B("asked(begin,rain)", "asker(owner)")], []),
        ("NOTHING: an unmarked deed (begin bathing) is not carried out", [B("asked(begin,bathing)", "asker(owner)")], []),
        ("her own idea, easily taken back: she does it", [B("idea(begin,airing)")], ["propose(begin,airing)"]),
        ("her own idea, not taken back: she asks", [B("idea(end,cooking)")], ["suggest(end,cooking)"]),
        ("her own idea, not hers to do: she asks", [B("idea(remove,food)")], ["suggest(remove,food)"]),
    ],
    "meaning": [
        ("a concept under one of her classes", [B("heard(broad,cooking)")], ["means(cooking)"]),
        ("a concept close to one of her classes", [B("heard(close,cooking)")], ["hint(cooking)"]),
    ],
    "all": [
        ("cooking on a dry day", [B("noted(begin,cooking)"), B("became(humidity,here,high)", "at(cooking,here)", "level_is(humidity,outside,low)")],
         ["why(humidity,high)", "cause(humidity,high,cooking,here)", "propose(begin,dehumidifying)", "propose(begin,airing)", "because(cooking,humidity,high)"]),
        ("cooking on a rainy day", [B("noted(begin,cooking)"), B("became(humidity,here,high)", "at(cooking,here)", "at(rain,outside)", "level_is(humidity,outside,high)")],
         ["why(humidity,high)", "cause(humidity,high,cooking,here)", "cause(humidity,high,rain,outside)", "carried(humidity,high,outside)", "propose(begin,dehumidifying)",
          "because(cooking,humidity,high)", "because(rain,humidity,high)", "because_from(outside,humidity,high)"]),
        ("the weather alone: frost, and it is cold inside", [B("became(temperature,here,low)", "at(frost,outside)")],
         ["why(temperature,low)", "cause(temperature,low,frost,outside)", "propose(begin,heating)", "propose(shut,opening)", "because(frost,temperature,low)"]),
        ("the forecast said warm, the sensor says cold", [B("differ(forecast,sensed)")], ["stands(sensed)", "overruled(forecast)"]),
        ("TO THE MODEL: warm inside, frost outside, nothing explains it", [B("became(temperature,here,high)", "at(frost,outside)", "level_is(temperature,outside,low)")], ["why(temperature,high)"]),
        ("TO THE MODEL: humid, nothing known", [B("became(humidity,here,high)")], ["why(humidity,high)"]),
        ("what the cooking waited on is over", [B("noted(begin,cooking)"), B("started_for(cooking)"), B("over_for(cooking)")], ["propose(resume,cooking)"]),
        ("cooking is planned, food is short", [B("short(food)", "coming(cooking)")], ["propose(add,food)", "wanted_for(food,cooking)"]),
        ("a storm is foretold, somebody sleeps", [B("ahead(storm,outside)", "at(sleep,here)")], ["foreseen(sleep,storm,noise,high)"]),
        ("the owner starts the washing at night: held, and doubted", [B("asked(begin,washing)", "asker(owner)", "part(night)")],
         ["held(begin,washing)", "doubt(begin,washing)", "because(washing,noise,high)"]),
        ("the owner starts the washing by day: held, nothing against it", [B("asked(begin,washing)", "asker(owner)", "part(day)")], ["held(begin,washing)", "weigh(begin,washing)"]),
        ("a guest removes from a list", [B("asked(remove,food)", "asker(guest)")], ["turned_away(remove,food)"]),
        ("rest begins, music next door", [B("joined(rest,music,beside)")], ["cause(noise,high,music,beside)", "propose(lower,music)", "propose(shut,opening)", "because(music,noise,high)"]),
        ("everybody leaves the cooking", [B("noted(begin,cooking)"), B("became(presence,here,low)", "at(cooking,here)")], ["propose(pause,cooking)", "because(cooking,presence,low)"]),
        ("NOTHING: rest begins where cooking goes on", [B("joined(rest,cooking,here)")], []),
    ],
}

if __name__ == "__main__":
    root, ok, n = sys.argv[1], True, 0
    for d, table in CASES.items():
        folder = os.path.join(root, "sim") if d == "all" else os.path.join(root, d, "sim")
        for f in os.listdir(folder):
            if f.endswith((".repl", ".out")):
                os.remove(os.path.join(folder, f))
        print(d + ":")
        for i, (name, beats, want) in enumerate(table, 1):
            ok &= write(folder, i, name, beats, want); n += 1
    print(f"\n{n} traces written: {'all as expected' if ok else 'SOME DIFFER'}")
