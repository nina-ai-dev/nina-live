#!/usr/bin/env python3
"""A design check for the plugin bridge (not runtime code): the persona's image and a plugin's image are built
apart; this stands in for the Go link between their ports. It (1) checks a plugin's ontology.yaml against the
persona's vocabulary and the plugin's own intents, as an install would, (2) carries one request across with
`metisc --run` on each side, (3) shows the persona's image does not change when a plugin does.

    METISC=… check/proto.py > check/proto-results.txt
"""
import os, re, shutil, subprocess, sys, tempfile
import yaml

HERE = os.path.dirname(os.path.abspath(__file__))
PROTO = os.path.join(HERE, "..", "llp", "proto")
METISC = os.environ.get("METISC", os.path.expanduser("~/repo/pascal-main/perotheia-packages/metis-lang/src/metisc"))


def sh(*a, cwd=None):
    return subprocess.run(a, cwd=cwd, capture_output=True, text=True).stdout


def types(path):
    out = {}
    for name, body in re.findall(r"^type (\w+) \{([^}]*)\}", open(path).read(), re.M):
        ms = []
        toks = body.split()
        i = 0
        while i < len(toks):
            if i + 2 < len(toks) and toks[i + 1] == "..":
                p = re.match(r"([a-z_]*)(\d+)", toks[i]).group(1)
                lo, hi = int(toks[i][len(p):]), int(toks[i + 2][len(p):])
                ms += [f"{p}{k}" for k in range(lo, hi + 1)]
                i += 3
            else:
                ms.append(toks[i]); i += 1
        out[name] = ms
    return out


def catalog(path):
    return " ".join(re.search(r"^catalog (\w+) (\d+)\.", open(path).read(), re.M).groups())


def check(persona, pdir):
    """An install's check of one plugin domain → (bridge, [reasons it is refused])."""
    onto = yaml.safe_load(open(os.path.join(pdir, "ontology.yaml")))
    intent = yaml.safe_load(open(os.path.join(pdir, "intent.yaml")))
    voc = types(os.path.join(persona, "shared", "capacity.llp"))
    own = types(os.path.join(pdir, onto["domain"] + ".llp"))
    have = {"vocab": catalog(os.path.join(persona, "onto", "vocab.llp")), "intent": catalog(os.path.join(persona, "onto", "intent.llp"))}
    speaks = onto.get("speaks") or {}
    why = [f"it speaks {k} '{speaks.get(k, 'nothing')}', this Nina has '{v}'" for k, v in have.items() if speaks.get(k) != v]
    rules = set(re.findall(r"^\s*(\w+) \[\w+\] :", open(os.path.join(pdir, onto["domain"] + ".llp")).read(), re.M))
    for r, reason in (onto.get("reasons") or {}).items():
        if r not in rules:
            why.append(f"reason for '{r}', which is not a rule of {onto['domain']}")
        if reason not in voc["reason"]:
            why.append(f"reason '{reason}' is not in Nina's vocabulary ({' '.join(voc['reason'])})")
    verbs = {m["verb"]: m["atom"] for m in intent["map"]}
    for t, c in onto["classes"].items():
        if t not in own:
            why.append(f"class source '{t}' is not a type of {onto['domain']}")
        if c["is"] not in voc["class"]:
            why.append(f"class '{c['is']}' is not in Nina's vocabulary ({' '.join(voc['class'])})")
        if c["slot"] not in intent["slots"]:
            why.append(f"slot '{c['slot']}' is not a slot of its intents")
    for a, m in onto["acts"].items():
        if a not in voc["act"]:
            why.append(f"act '{a}' is not in Nina's vocabulary ({' '.join(voc['act'])})")
        if m["intent"] not in verbs:
            why.append(f"act '{a}' maps to intent '{m['intent']}', which the domain does not have")
        if m["class"] not in onto["classes"]:
            why.append(f"act '{a}' is about '{m['class']}', which the bridge does not map")
        if a not in onto.get("confirms", {}):
            why.append(f"act '{a}' has no confirming reading: it could never be told as done")
    onto["_verbs"], onto["_dir"] = verbs, pdir
    return onto, why


def run(llp, inits, tmp, name):
    f = os.path.join(os.path.dirname(llp), "case_" + name + ".llp")   # beside its program: includes resolve as written
    open(f, "w").write(open(llp).read() + "".join(f"#init {a} 1\n" for a in inits) + "#steps 6\n#seeds 1\n")
    out = sh(METISC, "--run", f)
    os.remove(f)
    fired = re.search(r"^T 1 (.*)$", out, re.M)
    final = re.search(r"^F 1 \S+ ?(.*)$", out, re.M)
    return (fired.group(1) if fired else "-"), dict(x.rsplit(":", 1) for x in (final.group(1).split() if final else []))


def image(d, *args):
    out = sh(METISC, *args, cwd=d)
    return re.search(r"^image \S+ (v-\w+)", out, re.M).group(1)


def main():
    tmp = tempfile.mkdtemp()
    p = os.path.join(tmp, "proto")
    shutil.copytree(PROTO, p)
    persona, lampd = os.path.join(p, "persona"), os.path.join(p, "plugins", "lamp", "domains")
    print("== two images, built apart")
    pi0 = image(persona, "build", ".")
    li0 = image(lampd, "--link", "lamp")
    print("persona image built; plugin image built; they share no file but the plugin's ontology.yaml names the persona's vocabulary")

    print("== install check: lamp")
    bridge, why = check(persona, os.path.join(lampd, "lamp"))
    print("accepted" if not why else "REFUSED: " + "; ".join(why))
    print("offers:", ", ".join(f"{a} on a {m['class']}" for a, m in bridge["acts"].items()))

    print("== one request across the two images (the Go link's part done here)")
    binding = {"x1": ("lamp", "l8")}     # the runtime's ledger: a referent slot -> a plugin's own handle
    cls = bridge["classes"]["light"]["is"]   # refers(x1, light): from the bridge, not typed in; the persona's table lifts it to device
    fired, st = run(os.path.join(persona, "initiative", "initiative.llp"), ["came_home", "welcome(switch_on,x1)", f"refers(x1,{cls})"], tmp, "p1")
    print("persona:", fired, "->", sorted(k for k in st if k.startswith(("propose", "waiting"))))
    act, ref = re.match(r"propose\((\w+),(\w+)\)", next(k for k in st if k.startswith("propose"))).groups()
    plugin, handle = binding[ref]
    m = bridge["acts"][act]
    atom = re.sub(r"\{[^}]*\}", handle, bridge["_verbs"][m["intent"]])
    print(f"link: propose({act},{ref}) -> plugin {plugin}, intent {m['intent']}, {bridge['classes'][m['class']]['slot']}={handle} -> ask_lamp * {atom}")
    for label, state in (("the lamp is dark", f"dark({handle})"), ("the lamp is already lit", f"lit({handle})")):
        fired, st = run(os.path.join(lampd, "lamp", "lamp.llp"), ["ask_lamp", atom, state], tmp, "l1")
        outcome = next(k for k in st if k.startswith(("done", "refused")))
        # asked is not done: a done command is confirmed only by the world's reading (here: taken as read)
        rule = fired.split("[")[0]
        back = f"confirmed({act},{ref})" if outcome.startswith("done") else f"declined({act},{ref},{bridge['reasons'].get(rule, 'cannot')})"
        fired2, st2 = run(os.path.join(persona, "initiative", "initiative.llp"), [f"waiting({act},{ref})", back], tmp, "p2")
        print(f"plugin ({label}): {fired} -> {outcome}; link: {back}; persona: {fired2} -> {sorted(k for k in st2 if k.startswith(('thanks', 'sorry', 'fine')))}")

    print("== refused at install, with the reason")
    for label, edit in (("an act Nina's vocabulary lacks", lambda o: o["acts"].update(brew={"class": "light", "intent": "ON"})),
                        ("an intent the domain lacks", lambda o: o["acts"]["switch_off"].update(intent="DIM")),
                        ("written for another vocabulary version", lambda o: o["speaks"].update(vocab="onto_vocab 2")),
                        ("no confirming reading", lambda o: o["confirms"].pop("switch_on")),
                        ("says nothing of what it speaks", lambda o: o.pop("speaks")),
                        ("a reason Nina's vocabulary lacks", lambda o: o["reasons"].update(on_already="busy"))):
        bad = os.path.join(tmp, "bad"); shutil.rmtree(bad, ignore_errors=True); shutil.copytree(os.path.join(lampd, "lamp"), bad)
        o = yaml.safe_load(open(os.path.join(bad, "ontology.yaml"))); edit(o); yaml.safe_dump(o, open(os.path.join(bad, "ontology.yaml"), "w"))
        print(f"{label}: " + "; ".join(check(persona, bad)[1]))

    print("== a plugin changes; the persona's image does not")
    f = os.path.join(lampd, "lamp", "lamp.llp")
    src = open(f).read()
    open(f, "w").write(src.replace("type light {l1 .. l16 lx}.", "type light {l1 .. l64 lx}."))
    shutil.rmtree(os.path.join(lampd, "build"), ignore_errors=True)
    li1, pi1 = image(lampd, "--link", "lamp"), image(persona, "build", ".")
    print("plugin image changed:", li0 != li1, "| persona image unchanged:", pi0 == pi1)
    n = lambda llp: sum(l.startswith("E ") for l in sh(METISC, "--wire", llp, cwd=os.path.dirname(llp)).splitlines())
    print("ground events with 64 lamps: the persona's initiative", n(os.path.join(persona, "initiative", "initiative.llp")), "| the plugin's lamp", n(f))
    shutil.rmtree(tmp)


if __name__ == "__main__":
    main()
