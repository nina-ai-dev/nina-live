#!/usr/bin/env python3
"""Nina's ontology by reasoning domain: consistency, then simulation (a design check; no model, no Go, no plugin).

  1. each domain compiles with exactly the domains it says it needs
  2. consistency: the flaw_* relations each domain defines must be empty; one bad row per flaw shows each can fire
  3. what is left open (held by default), and which atoms more than one rule family touches
  4. package-local simulation: each domain alone with what it needs
  5. composition-local simulation: all domains as one program, over several beats
  6. the gate a candidate row passes before a person sees it
  7. size

The knowledge and the cases were written by the same author: this shows the ontology is coherent, not that it is true.

    METISC=… check/ontology.py > check/ontology-results.txt
"""
import os, re, shutil, subprocess, sys, tempfile
from collections import Counter

HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "llp", "ontology")
METISC = os.environ.get("METISC", os.path.expanduser("~/repo/perotheia-packages/metis-lang/src/metisc"))
ORDER = "kinds qualities evidence activity time resources influence agency meaning".split()
HEAD = "catalog sim 1.\nlayers (dyn).\nstages (reason).\n"
MEMORY = ("going(", "awaits(")          # what the ontology itself keeps from beat to beat
INSIDE = ("want(", "want_from(")        # left-overs of a beat, which the host drops
SEEDS = 6


def sh(*a):
    r = subprocess.run(a, capture_output=True, text=True)
    return r.stdout + r.stderr


def needs(root, d):
    m = re.search(r"^% needs: (.*)$", open(os.path.join(root, d, d + ".llp")).read(), re.M)
    return [x for x in m.group(1).split() if x != "-"]


def closure(root, d):
    out = []
    for n in needs(root, d):
        out += [x for x in closure(root, n) if x not in out]
    return out + [d]


def program(root, domains, extra=""):
    """A program of these domains, in the fixed order: schema, then knowledge, for each."""
    ds = [d for d in ORDER if d in domains]
    return HEAD + "".join(f'include "{d}/{d}.llp".\ninclude "{d}/facts.llp".\n' for d in ds) + extra


def write(root, name, text):
    p = os.path.join(root, name)
    open(p, "w").write(text)
    return p


def schema(root):
    """Every bwd relation and every pred, with its argument types and the domain that declares it."""
    bwd, pred = {}, {}
    for d in ORDER:
        s = open(os.path.join(root, d, d + ".llp")).read()
        for n, a in re.findall(r"^bwd (\w+)\(([^)]*)\)", s, re.M):
            bwd[n] = ([x.strip() for x in a.split(",")], d)
        for n, a in re.findall(r"^pred (\w+)(?:\(([^)]*)\))? :", s, re.M):
            pred[n] = ([x.strip() for x in a.split(",")] if a else [], d)
    return bwd, pred


def extents(root, domains, names, bwd):
    """The members of derived relations, read off the compiler's grounding (no closure is redone here)."""
    extra = "namespace audit produce (dyn).\npred probe : audit.\n"
    for n in names:
        vs = [f"V{i}" for i in range(len(bwd[n][0]))]
        extra += f"pred got_{n}({', '.join(bwd[n][0])}) : audit.\n"
    extra += "stage reason {\n" + "".join(
        f"  %% .\n  list_{n} [dyn] : $probe * {n}({', '.join(f'V{i}' for i in range(len(bwd[n][0])))}) -o got_{n}({', '.join(f'V{i}' for i in range(len(bwd[n][0])))}).\n"
        for n in names) + "}\n"
    p = write(root, "audit_case.llp", program(root, domains, extra))
    wire = sh(METISC, "--wire", p)
    err = [l for l in sh(METISC, "--diagnostics", p).splitlines() if l.startswith("error")]
    os.remove(p)
    got = {n: set() for n in names}
    for n, args in re.findall(r"o got_(\w+)\(([^)]*)\) 1", wire):
        got[n].add(tuple(args.split(",")))
    return got, err


def run(root, domains, beats, seeds=SEEDS):
    """Beats of one program → for each beat the set of new atoms, and whether every seed agreed."""
    state, outs, same = Counter(), [], True
    for inits in beats:
        st = state + Counter(inits)
        p = write(root, "beat_case.llp", program(root, domains, "".join(f"#init {a} {n}\n" for a, n in st.items()) + f"#steps 40\n#seeds {seeds}\n"))
        out = sh(METISC, "--run", p)
        os.remove(p)
        finals = []
        for line in re.findall(r"^F \d+ \S+ ?(.*)$", out, re.M):
            finals.append(Counter({k: int(v) for k, v in (x.rsplit(":", 1) for x in line.split())}))
        if len(finals) != seeds:
            return [["DID NOT RUN: " + out.strip().splitlines()[-1][:120]]], False
        news = [frozenset(a for a in f - st if not a.startswith(MEMORY + INSIDE)) for f in finals]
        same = same and len(set(news)) == 1 and len({frozenset((k, v) for k, v in f.items() if k.startswith(MEMORY)) for f in finals}) == 1
        outs.append(sorted(news[0]))
        state = Counter({k: v for k, v in finals[0].items() if k.startswith(MEMORY)})
    return outs, same


def cases(root, domains, table):
    ok_all = True
    for name, beats, want in table:
        outs, same = run(root, domains, beats)
        ok = outs[-1] == sorted(want) and same and all(not o for o in outs[:-1])
        ok_all &= ok
        print(f"  {'pass' if ok else 'FAIL'}  {name:58}{', '.join(outs[-1]) or '-'}" + ("" if same else "   SEEDS DISAGREE") + ("" if ok or outs[-1] == sorted(want) else f"\n        wanted: {', '.join(sorted(want)) or '-'}"))
    return ok_all


B = lambda *a: list(a)

LOCAL = {
    "qualities": [
        ("humid here: a question", [B("became(humidity,here,high)")], ["why(humidity,high)"]),
        ("NOTHING: loud here (nobody asks why by itself)", [B("became(noise,here,high)")], []),
        ("NOTHING: humid outside", [B("became(humidity,outside,high)")], []),
    ],
    "evidence": [
        ("a sensor and the forecast disagree: the sensor stands", [B("claim(sensed,temperature,outside,low)", "claim(forecast,temperature,outside,high)")],
         ["stands(sensed,temperature,outside,low)", "overruled(forecast,temperature,outside,high)"]),
        ("a sensor and the forecast agree", [B("claim(sensed,temperature,outside,low)", "claim(forecast,temperature,outside,low)")], ["backed(temperature,outside,low)"]),
        ("an inference and a report disagree: unsure", [B("claim(inferred,presence,here,low)", "claim(reported,presence,here,high)")], ["unsure(presence,here)"]),
        ("NOTHING: one claim", [B("claim(forecast,temperature,outside,high)")], []),
        ("NOTHING: claims about two spheres", [B("claim(sensed,temperature,here,high)", "claim(forecast,temperature,outside,low)")], []),
    ],
    "activity": [
        ("what it waited on is over: go on", [B("noted(begin,cooking)"), B("started_for(cooking)"), B("over_for(cooking)")], ["idea(resume,cooking)"]),
        ("NOTHING: something is over that nobody waits on", [B("noted(begin,cooking)"), B("over_for(cooking)")], []),
        ("NOTHING: the wait was dropped", [B("noted(begin,cooking)"), B("started_for(cooking)"), B("dropped_for(cooking)"), B("over_for(cooking)")], []),
        ("it ends", [B("noted(begin,music)"), B("noted(end,music)")], ["ended(music)"]),
        ("NOTHING: a supply does not go on", [B("noted(begin,food)")], []),
    ],
    "time": [
        ("cooking is over: a meal usually follows", [B("ended(cooking)")], ["next_up(meal)"]),
        ("NOTHING: music is over", [B("ended(music)")], []),
    ],
    "resources": [
        ("cooking is coming, food is short", [B("short(food)", "coming(cooking)")], ["idea(add,food)", "wanted_for(food,cooking)"]),
        ("NOTHING: food is short, nothing is coming", [B("short(food)")], []),
        ("NOTHING: cleaner is short, cooking is coming", [B("short(cleaner)", "coming(cooking)")], []),
    ],
    "influence": [
        ("humid, cooking here, outside not known", [B("why(humidity,high)", "at(cooking,here)")],
         ["cause(humidity,high,cooking,here)", "idea(begin,dehumidifying)", "because(cooking,humidity,high)"]),
        ("humid, cooking here, dry outside: airing helps too", [B("why(humidity,high)", "at(cooking,here)", "level_is(humidity,outside,low)")],
         ["cause(humidity,high,cooking,here)", "idea(begin,dehumidifying)", "idea(begin,airing)", "because(cooking,humidity,high)"]),
        ("humid, cooking here, rain outside: airing does not help", [B("why(humidity,high)", "at(cooking,here)", "at(rain,outside)", "level_is(humidity,outside,high)")],
         ["cause(humidity,high,cooking,here)", "cause(humidity,high,rain,outside)", "carried(humidity,high,outside)", "idea(begin,dehumidifying)",
          "because(cooking,humidity,high)", "because(rain,humidity,high)", "because_from(outside,humidity,high)"]),
        ("cold, frost outside", [B("why(temperature,low)", "at(frost,outside)")],
         ["cause(temperature,low,frost,outside)", "idea(begin,heating)", "idea(shut,opening)", "because(frost,temperature,low)"]),
        ("two causes here: both are named", [B("why(humidity,high)", "at(cooking,here)", "at(washing,here)")],
         ["cause(humidity,high,cooking,here)", "cause(humidity,high,washing,here)", "idea(begin,dehumidifying)", "because(cooking,humidity,high)", "because(washing,humidity,high)"]),
        ("NOTHING: humid, nothing known", [B("why(humidity,high)")], []),
        ("NOTHING: humid, cooking next door (it does not travel)", [B("why(humidity,high)", "at(cooking,beside)")], []),
        ("NOTHING: warm, frost outside", [B("why(temperature,high)", "at(frost,outside)", "level_is(temperature,outside,low)")], []),
        ("rest here, music next door", [B("joined(rest,music,beside)")],
         ["cause(noise,high,music,beside)", "idea(lower,music)", "idea(shut,opening)", "because(music,noise,high)"]),
        ("viewing here, sunshine outside", [B("joined(viewing,sunshine,outside)")], ["cause(light,high,sunshine,outside)", "idea(begin,shading)", "because(sunshine,light,high)"]),
        ("NOTHING: rest here, cooking here", [B("joined(rest,cooking,here)")], []),
        ("everybody leaves the cooking", [B("became(presence,here,low)", "at(cooking,here)")], ["idea(pause,cooking)", "because(cooking,presence,low)"]),
        ("NOTHING: everybody leaves the music", [B("became(presence,here,low)", "at(music,here)")], []),
        ("a storm is foretold, somebody sleeps", [B("ahead(storm,outside)", "at(sleep,here)")], ["foreseen(sleep,storm,noise,high)"]),
        ("NOTHING: rain is foretold, somebody sleeps", [B("ahead(rain,outside)", "at(sleep,here)")], []),
        ("a second look: washing where a meeting goes on", [B("weigh(begin,washing)", "at(meeting,here)")], ["doubt(begin,washing)", "because(washing,noise,high)"]),
        ("a second look: washing at night", [B("weigh(begin,washing)", "part(night)")], ["doubt(begin,washing)", "because(washing,noise,high)"]),
        ("NOTHING: a second look: washing by day, cooking going on", [B("weigh(begin,washing)", "part(day)", "at(cooking,here)")], []),
        ("NOTHING: a second look: ending the washing at night", [B("weigh(end,washing)", "part(night)")], []),
    ],
    "agency": [
        ("a guest turns the music up", [B("asked(raise,music)", "asker(guest)")], ["go(raise,music)"]),
        ("a guest adds to a list", [B("asked(add,food)", "asker(guest)")], ["turned_away(add,food)"]),
        ("the owner ends the cooking: held for a second look", [B("asked(end,cooking)", "asker(owner)")], ["held(end,cooking)", "weigh(end,cooking)"]),
        ("NOTHING: nobody begins rain", [B("asked(begin,rain)", "asker(owner)")], []),
        ("NOTHING: an unmarked deed (begin bathing) is not carried out", [B("asked(begin,bathing)", "asker(owner)")], []),
        ("her own idea she may carry out", [B("idea(add,food)")], ["propose(add,food)"]),
        ("her own idea she may not", [B("idea(begin,airing)")], ["suggest(begin,airing)"]),
    ],
    "meaning": [
        ("a concept under one of her kinds", [B("heard(broad,cooking)")], ["means(cooking)"]),
        ("a concept close to one of her kinds", [B("heard(close,cooking)")], ["hint(cooking)"]),
    ],
}

WHOLE = [
    ("cooking on a dry day", [B("noted(begin,cooking)"), B("became(humidity,here,high)", "at(cooking,here)", "level_is(humidity,outside,low)")],
     ["why(humidity,high)", "cause(humidity,high,cooking,here)", "suggest(begin,dehumidifying)", "suggest(begin,airing)", "because(cooking,humidity,high)"]),
    ("cooking on a rainy day", [B("noted(begin,cooking)"), B("became(humidity,here,high)", "at(cooking,here)", "at(rain,outside)", "level_is(humidity,outside,high)")],
     ["why(humidity,high)", "cause(humidity,high,cooking,here)", "cause(humidity,high,rain,outside)", "carried(humidity,high,outside)", "suggest(begin,dehumidifying)",
      "because(cooking,humidity,high)", "because(rain,humidity,high)", "because_from(outside,humidity,high)"]),
    ("the weather alone: frost, and it is cold inside", [B("became(temperature,here,low)", "at(frost,outside)")],
     ["why(temperature,low)", "cause(temperature,low,frost,outside)", "suggest(begin,heating)", "suggest(shut,opening)", "because(frost,temperature,low)"]),
    ("the forecast said warm, the sensor says cold", [B("claim(forecast,temperature,outside,high)", "claim(sensed,temperature,outside,low)")],
     ["stands(sensed,temperature,outside,low)", "overruled(forecast,temperature,outside,high)"]),
    ("TO THE MODEL: warm inside, frost outside, nothing explains it", [B("became(temperature,here,high)", "at(frost,outside)", "level_is(temperature,outside,low)")], ["why(temperature,high)"]),
    ("TO THE MODEL: humid, nothing known", [B("became(humidity,here,high)")], ["why(humidity,high)"]),
    ("what the cooking waited on is over", [B("noted(begin,cooking)"), B("started_for(cooking)"), B("over_for(cooking)")], ["propose(resume,cooking)"]),
    ("cooking is planned, food is short", [B("short(food)", "coming(cooking)")], ["propose(add,food)", "wanted_for(food,cooking)"]),
    ("a storm is foretold, somebody sleeps", [B("ahead(storm,outside)", "at(sleep,here)")], ["foreseen(sleep,storm,noise,high)"]),
    ("the owner starts the washing at night: held, and doubted", [B("asked(begin,washing)", "asker(owner)", "part(night)")],
     ["held(begin,washing)", "doubt(begin,washing)", "because(washing,noise,high)"]),
    ("the owner starts the washing by day: held, nothing against it", [B("asked(begin,washing)", "asker(owner)", "part(day)")], ["held(begin,washing)", "weigh(begin,washing)"]),
    ("a guest removes from a list", [B("asked(remove,food)", "asker(guest)")], ["turned_away(remove,food)"]),
    ("the cooking ends: a meal usually follows", [B("noted(begin,cooking)"), B("noted(end,cooking)")], ["next_up(meal)"]),
    ("rest begins, music next door", [B("joined(rest,music,beside)")], ["cause(noise,high,music,beside)", "suggest(lower,music)", "suggest(shut,opening)", "because(music,noise,high)"]),
    ("everybody leaves the cooking", [B("noted(begin,cooking)"), B("became(presence,here,low)", "at(cooking,here)")], ["suggest(pause,cooking)", "because(cooking,presence,low)"]),
    ("NOTHING: rest begins where cooking goes on", [B("joined(rest,cooking,here)")], []),
    ("NOTHING: something is over that nobody waits on", [B("noted(begin,cooking)"), B("over_for(cooking)")], []),
]

BAD = [  # (the flaw, the domain whose knowledge gets the row, the row)
    ("flaw_cycle", "kinds", "is_a(thing, cooking)."), ("flaw_kind", "kinds", "is_a(service, device)."),
    ("flaw_level", "qualities", "opposite(fair, fair)."), ("flaw_carry", "qualities", "carries(noise, here, here)."),
    ("flaw_rank", "evidence", "outranks(assumed, sensed)."), ("flaw_peer", "evidence", "peer(sensed, forecast)."),
    ("flaw_mark", "activity", "lasting(pause, cooking)."), ("flaw_undo", "activity", "undoes(set, set)."),
    ("flaw_order", "time", "precedes(cleaning, cooking)."),
    ("flaw_supply", "resources", "uses_up(cooking, music)."), ("flaw_user", "resources", "uses_up(food, cleaner)."),
    ("flaw_push", "influence", "pushes(cooking, temperature, low)."), ("flaw_self", "influence", "pushes(gathering, noise, high)."),
    ("flaw_ease", "influence", "eases(raise, play, noise)."), ("flaw_shield", "influence", "shields(shut, opening, noise, here)."),
    ("flaw_draw", "influence", "draws(cooking, outside)."),
    ("flaw_may", "agency", "barred(owner, begin)."), ("flaw_match", "meaning", "hints(exact)."),
]


def with_row(tmp, name, domain, row):
    root = os.path.join(tmp, name)
    shutil.copytree(SRC, root)
    open(os.path.join(root, domain, "facts.llp"), "a").write(row + "\n")
    return root


def flaws(root, bwd):
    names = [n for n in bwd if n.startswith("flaw_")]
    got, err = extents(root, ORDER, names, bwd)
    return {n: sorted(v) for n, v in got.items() if v}, err


def gate(tmp, bwd, name, domain, row):
    """A candidate row → the reason it is turned back, or what it changes."""
    root = with_row(tmp, name, domain, row)
    found, err = flaws(root, bwd)
    if err:
        return "turned back, it does not compile: " + re.sub(r"\s+", " ", err[0])[:110]
    if found:
        return "turned back, inconsistent: " + "; ".join(f"{n}{v[0]}" for n, v in found.items())
    changed = [n for n, beats, want in WHOLE if run(root, ORDER, beats)[0][-1] != sorted(want)]
    changed += [f"{d}: {n}" for d in ORDER for n, beats, want in LOCAL.get(d, []) if run(root, closure(root, d), beats)[0][-1] != sorted(want)]
    return "consistent; " + (f"changes {len(changed)} simulated case(s): {'; '.join(changed)}" if changed else "changes no simulated case") + "  -> for a person to approve"


def main():
    tmp = tempfile.mkdtemp()
    root = os.path.join(tmp, "base")
    shutil.copytree(SRC, root)
    bwd, pred = schema(root)

    print("== 1. each domain with exactly what it says it needs")
    for d in ORDER:
        p = write(root, "alone_case.llp", program(root, closure(root, d)))
        err = [l for l in sh(METISC, "--diagnostics", p).splitlines() if l.startswith("error")]
        n = sum(l.startswith("E ") for l in sh(METISC, "--wire", p).splitlines())
        os.remove(p)
        s = open(os.path.join(root, d, d + ".llp")).read()
        n_rel, n_rule = len(re.findall(r"^bwd ", s, re.M)), len(re.findall(r"^  \w+ \[dyn\]", s, re.M))
        n_row = len(re.findall(r"\w+\([^()]*\)\.", re.sub(r"%.*", "", open(os.path.join(root, d, "facts.llp")).read())))
        print(f"  {d:10} needs {', '.join(needs(root, d)) or '-':28} relations {n_rel:2}  rules {n_rule:2}  rows {n_row:3}  ground events {n:4}  {'compiles' if not err else 'ERROR ' + err[0][:80]}")
    whole = sh(METISC, "--diagnostics", os.path.join(root, "ontology.llp"))
    print("  all nine as ontology.llp:", "compiles" if "error" not in whole else whole[:200])

    print("\n== 2. consistency: the flaws each domain defines")
    found, err = flaws(root, bwd)
    names = [n for n in bwd if n.startswith("flaw_")]
    print(f"  {len(names)} kinds of flaw; found in the knowledge as it stands: {sum(map(len, found.values()))}" + "".join(f"\n    {n}: {v}" for n, v in found.items()))
    print("  one bad row for each, to see that it is caught:")
    for flaw, d, row in BAD:
        got, err = flaws(with_row(tmp, "bad-" + flaw, d, row), bwd)
        hit = got.get(flaw)
        print(f"    {'caught' if hit else 'MISSED'}  {row:42} {flaw}{hit[0] if hit else ''}" + (f"  (+{len(got) - 1} more kinds)" if hit and len(got) > 1 else ""))
    print("  flaws with no bad row tried:", sorted(set(names) - {f for f, _, _ in BAD}) or "none")

    print("\n== 3. what is left open, and what two rule families touch")
    got, _ = extents(root, ORDER, ["applying", "milding", "lastingly", "allowed", "barred", "beats", "peers", "within"], bwd)
    types = {}
    for d in ORDER:
        for n, b in re.findall(r"^type (\w+) \{([^}]*)\}", open(os.path.join(root, d, "facts.llp")).read(), re.M):
            types[n] = b.split()
    leaf = [k for k in types["kind"] if not any(a != k and b == k for a, b in got["within"])]
    un = sorted((d, k) for d, k in got["applying"] if k in leaf and (d, k) not in got["milding"] | got["lastingly"])
    print(f"  kinds {len(types['kind'])} ({len(leaf)} with nothing under them), deeds {len(types['deed'])}, qualities {len(types['quality'])}")
    print(f"  deeds that apply to a lowest kind and are not marked mild or lasting (so not carried out): {len(un)}: " + ", ".join(f"{d} {k}" for d, k in un))
    gaps = [(r, d) for r in types["role"] for d in types["deed"] if ((r, d) in got["allowed"]) + ((r, d) in got["barred"]) != 1]
    print(f"  role and deed pairs neither allowed nor barred, or both: {len(gaps)} {gaps or ''}")
    pairs = [(a, b) for i, a in enumerate(types["source"]) for b in types["source"][i + 1:]]
    und = [(a, b) for a, b in pairs if ((a, b) in got["beats"]) + ((b, a) in got["beats"]) + ((a, b) in got["peers"]) != 1]
    print(f"  pairs of sources with no order between them, or two: {len(und)} of {len(pairs)} {und or ''}")
    uses = {}
    for d in ORDER:
        s = open(os.path.join(root, d, d + ".llp")).read()
        for rule, lhs in re.findall(r"^  (\w+) \[dyn\] : (.*?)-o", s, re.M | re.S):
            for dollar, name in re.findall(r"(\$?)\b(\w+)(?:\(|\s|\*)", lhs):
                if name in pred:
                    uses.setdefault(name, {"spent": set(), "read": set()})["read" if dollar else "spent"].add(d)
    two = sorted(n for n, u in uses.items() if len(u["spent"]) > 1)
    print(f"  atoms spent by rules of more than one domain: {two or 'none'}")
    print("  atoms one rule spends and another only reads (the host gives one question a beat, so they do not race): " + ", ".join(sorted(n for n, u in uses.items() if u["spent"] and u["read"])))

    print(f"\n== 4. package-local simulation: each domain with only what it needs ({SEEDS} seeds a case; they must agree)")
    ok = True
    for d in ORDER:
        if d not in LOCAL:
            print(f"{d}: no rules; its relations are checked in 2 and through the domains that need it")
            continue
        print(f"{d} (with {', '.join(closure(root, d)[:-1]) or 'nothing'}):")
        ok &= cases(root, closure(root, d), LOCAL[d])

    print("\n== 5. composition-local simulation: all nine domains as one program")
    ok &= cases(root, ORDER, WHOLE)
    n_local = sum(len(v) for v in LOCAL.values())
    print(f"\n  {n_local + len(WHOLE)} cases ({n_local} local, {len(WHOLE)} composed): {'ALL PASS' if ok else 'SOME FAIL'}")

    print("\n== 6. the gate for a candidate row (from a model, a person or a catalog), before anybody is asked to approve it")
    for d, row in (("influence", "pushes(bathing, temperature, high)."), ("influence", "pushes(gathering, noise, high)."), ("influence", "pushes(vacuuming, noise, high)."),
                   ("influence", "minds(sleep, humidity, high)."), ("agency", "may(nina, begin)."), ("time", "expects(evening, play).")):
        print(f"  {d:10} {row:38} {gate(tmp, bwd, 'cand-' + ''.join(c for c in row if c.isalnum()), d, row)}")

    print("\n== 7. size")
    for extra in (0, 44, 132):
        r = os.path.join(tmp, f"big{extra}")
        shutil.copytree(SRC, r)
        p = os.path.join(r, "kinds", "facts.llp")
        s = open(p).read()
        names = [f"more{i}" for i in range(extra)]
        open(p, "w").write(s.replace("weather rain", " ".join(names) + " weather rain") + "".join(f"is_a({n}, procedure).\n" for n in names))
        print(f"  {len(types['kind']) + extra:3} kinds: the composed ontology grounds to {sum(l.startswith('E ') for l in sh(METISC, '--wire', os.path.join(r, 'ontology.llp')).splitlines())} events")
    shutil.rmtree(tmp)


if __name__ == "__main__":
    main()
