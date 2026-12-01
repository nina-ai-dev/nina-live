#!/usr/bin/env python3
"""What the public catalogs add to Nina's ontology (a design check; no model, no Go, nothing deployed).

  1. the persona's tables: are they consistent?
  2. the director: cross-domain cases, with cases that must do nothing
  3. a class its rules have never seen, added as rows only
  4. each relation taken away in turn: which cases need it
  5. the two plugin-side bases: every input in every state
  6. a plugin's words and concepts, matched as SKOS does

The cases and the rows were written by the same person: they show that the mechanism works, not how often it is right.

    METISC=… check/catalogs.py > check/catalogs-results.txt
"""
import itertools, os, re, shutil, subprocess, sys, tempfile
from collections import Counter
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import kitchen as K
import can

HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "llp", "catalogs")
METISC = K.METISC
PROPS = ["humidity", "temperature", "noise", "presence"]
OUT = ("propose(", "suggest(", "because(", "turned_away(", "doubt(")
EDGE = ("why(", "felt(", "met(", "short(", "over_for(", "started_for(", "dropped_for(", "asked(", "weigh(", "noted(")


def meet(c, d):
    """What the semantic world gives when a c and a d start to overlap in one place: each order, each property."""
    return [f"met({x},{y},{p})" for x, y in ((c, d), (d, c)) for p in PROPS]


class Director(K.Prog):
    def step(self, *atoms):
        """One beat → (outputs, the edges no rule took); everything but the director's own memory is then retracted."""
        _, st = self.beat(*atoms)
        out = sorted(a for a in st if a.startswith(OUT) for _ in range(st[a]))
        left = sorted(a for a in st if a.startswith(EDGE))
        for a in list(self.state):
            if a.startswith(OUT + EDGE + ("there(", "coming(", "acting(")):
                self.take(a)
        return out, left


# name → (the pair of domains, the beats before, the last beat, what must come out, the edges left for the model)
CASES = {
    "cooking makes it humid": ("cooking + ventilation", [["noted(start,cooking)"]], ["why(humidity,high)", "there(cooking)"],
                               ["because(cooking,humidity,high)", "suggest(switch_on,ventilation)"], []),
    "rest begins where music plays": ("rest + music", [["noted(start,sound)"], ["noted(start,rest)"]], meet("rest", "sound"),
                                      ["because(sound,noise,high)", "suggest(lower,sound)"], None),
    "a meeting begins where music plays": ("calendar + music", [["noted(start,sound)"], ["noted(start,meeting)"]], meet("meeting", "sound"),
                                           ["because(sound,noise,high)", "suggest(lower,sound)"], None),
    "everybody leaves the cooking": ("presence + cooking", [["noted(start,cooking)"]], ["felt(cooking,presence,low)"],
                                     ["because(cooking,presence,low)", "suggest(stop,cooking)"], []),
    "cooking is planned, a supply is short": ("plans + supplies + lists", [], ["short(consumable)", "coming(cooking)"], ["propose(add,consumable)"], []),
    "the timer for the cooking is over": ("cooking + timers", [["noted(start,cooking)"], ["started_for(cooking)"]], ["over_for(cooking)"],
                                          ["propose(resume,cooking)"], []),
    "a held act: music where a meeting is on": ("calendar + music", [["noted(start,meeting)"]], ["weigh(start,sound)", "there(meeting)"],
                                                ["because(sound,noise,high)", "doubt(start,sound)"], []),
    # ── must do nothing ──
    "NOTHING: humid, and nothing on explains it": ("(to the model)", [], ["why(humidity,high)"], [], ["why(humidity,high)"]),
    "NOTHING: humid after the cooking ended": ("(to the model)", [["noted(start,cooking)"], ["noted(stop,cooking)"]], ["why(humidity,high)"], [], ["why(humidity,high)"]),
    "NOTHING: humid where the cooking is not": ("(to the model)", [["noted(start,cooking)"]], ["why(humidity,high)"], [], ["why(humidity,high)"]),
    "NOTHING: a timer nobody waits on is over": ("", [["noted(start,cooking)"]], ["over_for(cooking)"], [], None),
    "NOTHING: the wait was dropped, its timer is over": ("", [["noted(start,cooking)"], ["started_for(cooking)"], ["dropped_for(cooking)"]],
                                                         ["over_for(cooking)"], [], None),
    "NOTHING: rest begins where cooking goes on": ("", [["noted(start,cooking)"], ["noted(start,rest)"]], meet("rest", "cooking"), [], None),
    "NOTHING: everybody leaves the music": ("", [["noted(start,sound)"]], ["felt(sound,presence,low)"], [], None),
    "NOTHING: a supply is short, nothing is planned": ("(to the model)", [], ["short(consumable)"], [], ["short(consumable)"]),
    "NOTHING: a held act with nothing against it": ("", [["noted(start,cooking)"]], ["weigh(start,sound)", "there(cooking)"], [], None),
    "NOTHING: turning music down in a meeting": ("", [["noted(start,meeting)"]], ["weigh(lower,sound)", "there(meeting)"], [], None),
}


def run_case(root, case):
    _, before, last, want, want_left = case
    d = Director(os.path.join(root, "persona", "director", "director.llp"))
    for b in before:
        out, _ = d.step(*b)
        if out:
            return False, f"an early answer: {out}", []
    out, left = d.step(*last)
    ok = out == sorted(want) and (want_left is None or left == want_left)
    return ok, out, left


def copy(tmp, name):
    root = os.path.join(tmp, name)
    shutil.copytree(SRC, root)
    return root


def edit(root, f):
    p = os.path.join(root, "persona", "shared", "capacity.llp")
    s = f(open(p).read())
    open(p, "w").write(s)


def builds(root):
    out = K.sh(METISC, "build", ".", cwd=os.path.join(root, "persona"))
    shutil.rmtree(os.path.join(root, "persona", "build"), ignore_errors=True)
    return re.search(r"^image \S+ v-", out, re.M) is not None


# ── 1 ──
def tables(root):
    cap = open(os.path.join(root, "persona", "shared", "capacity.llp")).read()
    T, F = K.types(os.path.join(root, "persona", "shared", "capacity.llp")), lambda n: set(K.facts(os.path.join(root, "persona", "shared", "capacity.llp"), n))
    isa = {}
    for a, b in F("is_a"):
        isa.setdefault(a, set()).add(b)
    def above(c, seen=()):
        return {c} | {x for b in isa.get(c, ()) if b not in seen for x in above(b, seen + (c,))}
    applies = lambda a, c: any((a, k) in F("applies") for k in above(c))
    bad = []
    for r, a in itertools.product(T["role"], T["act"]):
        n = ((r, a) in F("may")) + ((r, a) in F("barred"))
        if n != 1:
            bad.append(f"{r} {a}: in may and barred {n} times, not once")
    for c in T["class"]:
        if any(c in above(b) for b in isa.get(c, ())):
            bad.append(f"{c} is above itself")
    for p, l in itertools.product(T["property"], T["level"]):
        n = [x for x in F("counters") if x[2:] == (p, l)]
        if len(n) > 1:
            bad.append(f"{p} {l}: {len(n)} counters, the choice would be a draw: {n}")
    for c, p in itertools.product(T["class"], T["property"]):
        n = {a for a, k, q in F("eases") if q == p and k in above(c)}
        if len(n) > 1:
            bad.append(f"{c} {p}: eased by {sorted(n)}: a draw")
        if any(k in above(c) and (k, p, l) in F("pushes") and (k2, p, l) in F("minds") and k2 in above(c) for l in T["level"] for k in T["class"] for k2 in T["class"]):
            bad.append(f"{c} both pushes and minds {p}")
    for c in T["class"]:
        if len({a for a, k in F("guards") if k in above(c)}) > 1:
            bad.append(f"{c} has two guards")
    for rel, xs in (("eases", {(a, c) for a, c, _ in F("eases")}), ("counters", {(a, c) for a, c, _, _ in F("counters")}), ("guards", F("guards"))):
        for a, c in xs:
            if not applies(a, c):
                bad.append(f"{rel}: {a} does not apply to a {c}")
    n = sum(len(F(x)) for x in "pushes minds eases counters guards drives uses_up".split())
    print(f"{len(T['act'])} acts, {len(T['class'])} classes, {len(T['property'])} properties; {n} relation rows; problems: {len(bad)}" + "".join("\n  " + b for b in bad))


# ── 5 ──
def sweep(name, families, inputs, impossible=lambda st: False):
    wire = os.path.join(tempfile.mkdtemp(), "w")
    open(wire, "w").write(K.sh(METISC, "--wire", os.path.join(SRC, "bases", name + ".llp")))
    evs, tally, gaps = can.load(wire), Counter(), []
    for pick in itertools.product(*families):
        st = [a for x in pick if x for a in (x if isinstance(x, tuple) else (x,))]
        for i in inputs:
            if impossible(i, st):
                continue
            n = len(can.settle(evs, st, i)[0])
            tally[min(n, 2)] += 1
            if n != 1:
                gaps.append((n, i, " ".join(st)))
    print(f"{name}: {sum(tally.values())} (state, input) pairs: one rule takes it in {tally[1]}, none in {tally[0]}, several in {tally[2]}")
    for g in gaps[:8]:
        print("   ", g)


# ── 6 ──
USABLE = {"exactMatch", "broadMatch"}                       # ours: the plugin's concept IS hers, or lies wholly under it
WORDS_ONLY = {"closeMatch", "relatedMatch", "narrowMatch"}  # good for hearing a word, never for a rule


def concepts(classes, plugins):
    """Each plugin's concepts → (the voice's words, the reasons a plugin is refused)."""
    why, words = [], {}
    for plugin, cs in plugins.items():
        for c in cs:
            who = f"{plugin}:{c['id']}"
            if len(c["match"]) != 1:
                why.append(f"{who}: one match to one of her classes, not {len(c['match'])}")
                continue
            (kind, target), = c["match"].items()
            if kind not in USABLE | WORDS_ONLY:
                why.append(f"{who}: '{kind}' is not a SKOS match")
            if target not in classes:
                why.append(f"{who}: '{target}' is not one of her classes: a plugin adds none")
            if c.get("offers") and kind not in USABLE:
                why.append(f"{who}: it offers {', '.join(c['offers'])} on a {kind} only: the director would reason about {target}, which it may not be")
            seen = {}
            for label in ("pref", "alt", "hidden"):
                for lang, ws in (c.get(label) or {}).items():
                    ws = [ws] if isinstance(ws, str) else ws
                    if label == "pref" and len(ws) > 1:
                        why.append(f"{who}: {len(ws)} preferred labels in {lang} (SKOS S14: one)")
                    for w in ws:
                        k = (w.lower(), lang)
                        if k in seen and seen[k] != label:
                            why.append(f"{who}: '{w}' ({lang}) is both {seen[k]} and {label} (SKOS S13: never)")
                        seen[k] = label
                        words.setdefault(k, set()).add((who, kind, target))
    return words, why


def hear(words, word, lang):
    """A heard word → the mapping that rides with the request to the director and on to the plugin, unchanged."""
    hits = sorted(words.get((word.lower(), lang), ()))
    if not hits:
        return "not known: the model's own understanding"
    if len(hits) > 1:
        return "ask which: " + " or ".join(h[0] for h in hits)
    who, kind, target = hits[0]
    return f"{{word: {word}, concept: {who}, match: {kind}, class: {target}}}" + ("" if kind in USABLE else "  (words only: no rule may use the class)")


def main():
    tmp = tempfile.mkdtemp()
    base = copy(tmp, "base")
    print("== 1. the persona's tables\nher image builds:", builds(base)); tables(base)

    print("\n== 2. the director, over the relations only")
    for name, case in CASES.items():
        ok, out, left = run_case(base, case)
        told = [x for x in left if x.startswith(("why(", "short("))]
        print(f"{'pass' if ok else 'FAIL'}  {name:50}{case[0]:27}{', '.join(out) or '-'}" + (f"   left for the model: {', '.join(told)}" if told else ""))
    src = open(os.path.join(base, "persona", "director", "director.llp")).read()
    T = K.types(os.path.join(base, "persona", "shared", "capacity.llp"))
    rules = "\n".join(l for l in src[src.index("stage act {"):].splitlines() if not l.strip().startswith(("%", "#")))
    named = lambda ws: sorted(w for w in ws if re.search(rf"[(,]\s*{w}\s*[,)]", rules))
    print(f"what its rules name: classes {named(T['class'])}, properties {named(T['property'])}, levels {named(T['level'])}, acts {named(T['act'])}")
    two = Director(os.path.join(base, "persona", "director", "director.llp"))
    two.step("noted(start,cooking)"); two.step("noted(start,cooking)"); two.step("noted(stop,cooking)")
    print("two cookings begin and one ends; the director still has:", two.state["ongoing(cooking)"])

    print("\n== 3. laundry, a class no rule has seen: five rows, no rule")
    lau = copy(tmp, "laundry")
    edit(lau, lambda s: s.replace(" cooking task}", " cooking task laundry}") + "is_a(laundry, procedure).\nwithin(laundry, laundry).\ntheirs(laundry).\npushes(laundry, humidity, high).\npushes(laundry, noise, high).\n")
    print("builds:", builds(lau))
    for name, case in {
        "laundry makes it humid": ("", [["noted(start,laundry)"]], ["why(humidity,high)", "there(laundry)"], ["because(laundry,humidity,high)", "suggest(switch_on,ventilation)"], []),
        "rest begins beside the laundry": ("", [["noted(start,laundry)"], ["noted(start,rest)"]], meet("rest", "laundry"), ["because(laundry,noise,high)", "suggest(stop,laundry)"], None),
        "its own timer is over": ("", [["noted(start,laundry)"], ["started_for(laundry)"]], ["over_for(laundry)"], ["propose(resume,laundry)"], []),
        "NOTHING: everybody leaves the laundry": ("", [["noted(start,laundry)"]], ["felt(laundry,presence,low)"], [], None),
    }.items():
        ok, out, left = run_case(lau, case)
        print(f"{'pass' if ok else 'FAIL'}  {name:50}{', '.join(out) or '-'}")

    print("\n== 3b. harder: two causes, who carries it out, and size")
    d = os.path.join(lau, "persona", "director", "director.llp")
    case = os.path.join(os.path.dirname(d), "seeds_case.llp")
    inits = ["ongoing(cooking)", "ongoing(laundry)", "there(cooking)", "there(laundry)", "why(humidity,high)"]
    open(case, "w").write(re.sub(r"(?m)^#.*\n", "", open(d).read()) + "".join(f"#init {a} 1\n" for a in inits) + "#steps 8\n#seeds 40\n")
    res = Counter()
    for line in re.findall(r"(?m)^F \d+ \S+ (.*)$", K.sh(METISC, "--run", case)):
        res[", ".join(x.rsplit(":", 1)[0] for x in line.split() if x.startswith(("because(", "suggest(")))] += 1
    os.remove(case)
    print("cooking and laundry both explain the humidity (40 seeds):")
    for k, n in sorted(res.items()):
        print(f"  {n:2} x {k}")
    import glob, yaml
    isa = dict(K.facts(os.path.join(base, "persona", "shared", "capacity.llp"), "is_a"))
    up = lambda c: [c] + (up(isa[c]) if c in isa else [])
    offers = [(yaml.safe_load(open(f))["domain"], o["act"], o["class"]) for f in glob.glob(os.path.join(HERE, "..", "llp", "lift", "bridges", "*", "*", "ontology.yaml")) for o in (yaml.safe_load(open(f)).get("offers") or [])]
    said = sorted({a[a.index("(") + 1:-1] for c in CASES.values() for a in c[3] if a.startswith(("propose(", "suggest("))})
    for x in said:
        a, c = x.split(",")
        who = sorted({dom for dom, oa, oc in offers if oa == a and oc in up(c)})
        print(f"  {a} on a {c}: carried out by {', '.join(who) or 'NOBODY'} (the bridges of llp/lift)")
    for extra in (0, 18, 54):
        big = copy(tmp, f"big{extra}")
        names = [f"kind{i}" for i in range(extra)]
        edit(big, lambda s: s.replace(" cooking task}", " cooking task " + " ".join(names) + "}") + "".join(f"is_a({n}, procedure).\nwithin({n}, {n}).\ntheirs({n}).\n" for n in names))
        wire = K.sh(METISC, "--wire", os.path.join(big, "persona", "director", "director.llp"))
        print(f"  {18 + extra} classes: the director grounds to {sum(l.startswith('E ') for l in wire.splitlines())} events")

    print("\n== 4. one relation taken away at a time: the cases that then fail")
    for label, rows in (("what an activity does to a property (pushes)", "pushes"), ("what an activity cannot bear (minds)", "minds"), ("what lessens it (eases)", "eases"),
                        ("what moves a property back (counters)", "counters"), ("what to do at risk (guards)", "guards"), ("what it uses up (uses_up)", "uses_up"),
                        ("which acts set a thing going (drives)", "drives")):
        r = copy(tmp, "no-" + rows)
        edit(r, lambda s: re.sub(rf"(?m)^{rows}\(.*\n", "", s))
        print(f"{label:48}" + ("; ".join(n for n, c in CASES.items() if not run_case(r, c)[0]) or "none"))
    r = copy(tmp, "no-wait")
    p = os.path.join(r, "persona", "director", "director.llp"); s = open(p).read()
    open(p, "w").write(re.sub(r"(?m)^  wait(_over|_dropped)? \[dyn\][^\n]*\n", "", s))
    print(f"{'one waits on another it started (3 rules)':48}" + ("; ".join(n for n, c in CASES.items() if not run_case(r, c)[0]) or "none"))

    print("\n== 5. the plugin-side bases, every input in every state")
    def how(i, st):
        return False
    sweep("how_to_domain", [[("potential", "tools_free", "laid_out", "supplies"), ("potential", "tools_free", "lacking_some"),
                             ("under_way", "tools_held", "step_is(work)"), ("under_way", "tools_held", "step_is(wait)"), ("under_way", "tools_held", "step_is(last)"),
                             ("waiting", "tools_held", "step_is(wait)")]], ["cmd_start", "cmd_next", "cmd_resume", "cmd_stop"], how)
    # another device's command is always in flight too: it must never be taken for this one's
    def onoff(i, st):
        s = " ".join(st)
        return i.startswith("timed_out") and f"wants({i[10:-1]})" not in s
    sweep("on_off_domain", [["state_is(on)", "state_is(off)"], ["reach_is(answering)", "reach_is(silent)"],
                            ["idle_now", ("wants(on)", "in_flight(on)"), ("wants(off)", "in_flight(off)")]],
          ["cmd(on)", "cmd(off)", "observed(on)", "observed(off)", "timed_out(on)", "timed_out(off)"], onoff)
    b = os.path.join(tmp, "bases"); shutil.copytree(os.path.join(SRC, "bases"), b)
    h = K.Prog(os.path.join(b, "how_to_domain.llp"))
    h.beat("supplies", "laid_out", "cmd_start"); h.take("laid_out")
    print(f"how_to, started: supplies {h.state['supplies']}, tools in use {h.state['tools_held']}", end="")
    h.beat("cmd_stop")
    print(f"; stopped half way: supplies {h.state['supplies']} (used up), tools free {h.state['tools_free']} (given back)")
    o = K.Prog(os.path.join(b, "on_off_domain.llp"))
    o.beat("cmd(on)", "idle_now", "state_is(off)", "reach_is(answering)")
    for a in ("idle_now", "state_is(off)", "reach_is(answering)", "asked(on)", "actuate(on)"):
        o.take(a)
    o.beat("in_flight(off)")                                  # another device's
    o.beat("observed(off)", "wants(on)"); o.take("wants(on)")
    print(f"on_off, asked on, and it still reads off while another device's 'off' waits: in flight on {o.state['in_flight(on)']}, off {o.state['in_flight(off)']}, done {o.state['done(off)'] + o.state['done(on)']}")
    for broken, f, a, c in (("a stop that keeps the tools", "how_to_domain.llp", "stop [dyn] : cmd_stop * under_way * tools_held -o potential * tools_free", "stop [dyn] : cmd_stop * under_way * tools_held -o potential"),):
        s = open(os.path.join(b, f)).read(); assert a in s
        open(os.path.join(b, "broken.llp"), "w").write(s.replace(a, c))
        print(f"{broken}: metisc says", re.findall(r"^error (\S+)", K.sh(METISC, "--diagnostics", os.path.join(b, "broken.llp")), re.M))

    print("\n== 6. a plugin's concepts and words, matched to her classes as SKOS does")
    classes = T["class"]
    good = {"kitchen": [{"id": "recipe", "match": {"broadMatch": "cooking"}, "offers": ["start", "stop", "next", "resume"], "pref": {"en": "recipe", "ro": "rețetă"}, "alt": {"en": ["dish", "course"]}}],
            "music": [{"id": "station", "match": {"broadMatch": "sound"}, "offers": ["start", "stop"], "pref": {"en": "radio", "ro": "radio"}, "alt": {"en": ["station", "course"]}}],
            "home": [{"id": "hood", "match": {"broadMatch": "ventilation"}, "offers": ["switch_on"], "pref": {"en": "cooker hood", "ro": "hotă"}},
                     {"id": "steam", "match": {"relatedMatch": "cooking"}, "pref": {"en": "steam", "ro": "abur"}}]}
    words, why = concepts(classes, good)
    print("three plugins' concepts:", "accepted" if not why else why)
    for w, lang in (("rețetă", "ro"), ("cooker hood", "en"), ("steam", "en"), ("course", "en"), ("souffle", "en")):
        print(f"  heard '{w}' ({lang}) -> {hear(words, w, lang)}")
    one = lambda **kw: {"x": [dict({"id": "c", "match": {"broadMatch": "cooking"}, "offers": ["start"], "pref": {"en": "c"}}, **kw)]}
    for label, p in (("an offer on a close match", one(match={"closeMatch": "cooking"})), ("an offer on a narrower class of hers", one(match={"narrowMatch": "cooking"})),
                     ("a class she does not have", one(match={"exactMatch": "baking"})), ("two preferred labels in one language", one(pref={"en": ["a", "b"]})),
                     ("one word both preferred and alternative", one(pref={"en": "a"}, alt={"en": ["a"]})), ("a match that is not SKOS's", one(match={"sameAs": "cooking"}))):
        print(f"refused, {label}: " + ("; ".join(concepts(classes, p)[1]) or "ACCEPTED"))
    shutil.rmtree(tmp)


if __name__ == "__main__":
    main()
