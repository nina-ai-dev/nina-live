#!/usr/bin/env python3
"""Today's domains lifted to the ontology (a design check): a bridge for each of the twelve packages of the home
composition and the kitchen, checked against the lifted vocabulary and against each package's own intents and rules.
It changes no package: the bridges are overlaid on a temporary copy, and every image is rebuilt with and without them.

    RC=~/repo/redesign/rc2 METISC=… check/lift.py > check/lift-results.txt
"""
import os, re, shutil, subprocess, tempfile
import yaml

HERE = os.path.dirname(os.path.abspath(__file__))
LIFT = os.path.join(HERE, "..", "llp", "lift")
RC = os.path.expanduser(os.environ.get("RC", "~/repo/redesign/rc2"))
METISC = os.environ.get("METISC", os.path.expanduser("~/repo/perotheia-packages/metis-lang/src/metisc"))
REASONS = ["already", "cannot", "unreachable", "not_allowed", "unconfirmed", "no_plugin", "ambiguous"]


def sh(*a, cwd=None):
    return subprocess.run(a, cwd=cwd, capture_output=True, text=True).stdout


def facts(src, name):
    return {tuple(x.strip() for x in m.split(",")) for m in re.findall(rf"^{name}\(([^)]*)\)\.", src, re.M)}


class Vocab:
    def __init__(self, persona):
        cap = open(os.path.join(persona, "shared", "capacity.llp")).read()
        t = {n: b.split() for n, b in re.findall(r"^type (\w+) \{([^}]*)\}", cap, re.M)}
        self.acts, self.classes = t["act"], t["class"]
        self.applies_, self.may, self.isa = facts(cap, "applies"), facts(cap, "may"), dict(facts(cap, "is_a"))
        self.speaks = {k: " ".join(re.search(r"^catalog (\w+) (\d+)\.", open(os.path.join(persona, "onto", k + ".llp")).read(), re.M).groups()) for k in ("vocab", "intent")}

    def above(self, c):
        return [c] + (self.above(self.isa[c]) if c in self.isa else [])

    def applies(self, a, c):
        return any((a, k) in self.applies_ for k in self.above(c))


def sources(pdir):
    """The package's rules as text: its own files and what they include."""
    seen, out = set(), []
    def read(p):
        p = os.path.realpath(p)
        if p in seen or not os.path.exists(p):
            return
        seen.add(p); s = open(p).read(); out.append(s)
        for inc in re.findall(r'^include "([^"]+)"', s, re.M):
            read(os.path.join(os.path.dirname(p), inc))
    for f in sorted(os.listdir(pdir)):
        if f.endswith(".llp"):
            read(os.path.join(pdir, f))
    return "\n".join(out)


def check(v, pdir, bridge):
    b = yaml.safe_load(open(bridge))
    intent = yaml.safe_load(open(os.path.join(pdir, "intent.yaml")))
    src = sources(pdir)
    word = lambda x: {True: "ON", False: "OFF"}.get(x, x) if isinstance(x, bool) else str(x)   # YAML reads a bare ON or OFF as a boolean
    verbs = {word(m["verb"]) for m in intent["map"]}
    slots = set((intent.get("slots") or {}))
    refusing = set(re.findall(r"^\s*(\w+) \[\w+\] :[^\n]*-o[^\n]*(?:refused\(|\bno\b)", src, re.M))
    why = [f"it speaks {k} '{(b.get('speaks') or {}).get(k, 'nothing')}', this Nina has '{s}'" for k, s in v.speaks.items() if (b.get("speaks") or {}).get(k) != s]
    offers, asks, own = b.get("offers") or [], b.get("asks") or [], b.get("own") or []
    if not (offers or asks) and b.get("kind") not in ("reads", "replays"):
        why.append("it offers nothing and asks nothing, and does not say it only reads or replays")
    for kind, xs in (("offers", offers), ("asks", asks)):
        for o in xs:
            a, c = o["act"], o["class"]
            if a not in v.acts:
                why.append(f"{kind}: act '{a}' is not in Nina's vocabulary"); continue
            if c not in v.classes:
                why.append(f"{kind}: class '{c}' is not in Nina's vocabulary"); continue
            if not v.applies(a, c):
                why.append(f"{kind}: '{a}' does not apply to a {c}: her director would never admit it")
            if kind == "offers" and word(o["intent"]) not in verbs:
                why.append(f"offers: '{a}' maps to intent '{o['intent']}', which the domain does not have")
            if kind == "asks" and ("agent", a) not in v.may:
                why.append(f"asks: a plugin may not ask for '{a}'")
    for x in own:
        if word(x) not in verbs:
            why.append(f"own: intent '{x}' is not one of the domain's")
    for k, slot in (b.get("frame") or {}).items():
        if slot not in slots and slot not in ("words", "step.minutes", "this"):
            why.append(f"frame: '{slot}' is not a slot of the domain's intents")
    for r, reason in (b.get("reasons") or {}).items():
        if r not in refusing:
            why.append(f"reasons: '{r}' is not a refusing rule of the domain")
        if reason not in REASONS:
            why.append(f"reasons: '{reason}' is not one of the link's reasons")
    for o in offers:
        o["intent"] = word(o["intent"])
    own = [word(x) for x in own]
    acting = {o["intent"] for o in offers}
    if b.get("effects") == "world":
        for a in {o["act"] for o in offers}:
            if a not in (b.get("confirms") or {}):
                why.append(f"effects: world, and act '{a}' has no confirming reading")
    left = sorted(verbs - acting - set(own))
    if left:
        why.append(f"verbs neither offered nor its own: {', '.join(left)}")
    return b, why, dict(verbs=len(verbs), offered=len(acting), own=len(own), refusing=len(refusing), reasons=len(b.get("reasons") or {}))


def image(d, *args):
    m = re.search(r"^image \S+ (v-\w+)", sh(METISC, *args, cwd=d), re.M)
    return m.group(1) if m else "FAILED"


def main():
    tmp = tempfile.mkdtemp()
    persona = os.path.join(tmp, "persona"); shutil.copytree(os.path.join(LIFT, "persona"), persona)
    print("== her lifted image:", "builds" if image(persona, "build", ".") != "FAILED" else "FAILED")
    v = Vocab(persona)
    print(f"   vocabulary: {len(v.acts)} acts, {len(v.classes)} classes ({v.speaks['vocab']})")
    # each domain is read from the repository that owns it, never through nina-narratives' links
    OWNERS = {"home-assistant": ("nina-ha-plugin/domains", "lights air media comfort scenes".split()),
              "google-services": ("nina-google-plugin/domains", ["agenda"]),
              "persona": ("nina-narratives/devices", "timers music habits glow temperament escalate".split())}
    print("\n== where each domain lives (checked on disk, not from the manifests)")
    # the user, 2026-12-01: glow is managed by Home Assistant (its package has not moved yet); music is the persona's
    FILED = {"glow": "home-assistant"}
    place = {}
    for plugin, (rel, ds) in OWNERS.items():
        root = os.path.join(RC, rel)
        for d in ds:
            assert not os.path.islink(os.path.join(root, d)), f"{rel}/{d} is a link"
            place[d] = (FILED.get(d, plugin), os.path.join(root, d))
        back = [x for x in ("shared", "iface") if os.path.islink(os.path.join(root, x))]
        print(f"{plugin:16}{rel}: {' '.join(ds)}" + (f"   (its {' and '.join(back)} are links into {os.path.relpath(os.path.realpath(os.path.join(root, back[0])), RC).split(os.sep)[0]}: not self-contained)" if back else ""))
    links = sorted(d for d in os.listdir(os.path.join(RC, "nina-narratives", "devices")) if os.path.islink(os.path.join(RC, "nina-narratives", "devices", d)))
    print("to move: glow's package is in nina-narratives; its bridge is filed under home-assistant, where the user says it belongs")
    print(f"nina-narratives/devices holds links, not copies, for: {' '.join(links)}")
    kit = os.path.join(tmp, "kitchen"); shutil.copytree(os.path.join(LIFT, "..", "kitchen", "plugins", "kitchen", "domains", "kitchen"), kit)
    place["kitchen"] = ("kitchen-plugin", kit)
    pkgs = [d for _, (_, ds) in OWNERS.items() for d in ds]
    print("\n== each domain's bridge, checked as an install would")
    print(f"{'plugin':17}{'domain':13}{'verbs':>6}{'offered':>9}{'its own':>9}{'refusals':>10}{'with a reason':>15}  result")
    bridges, tot = {}, dict(verbs=0, offered=0, own=0)
    for p in pkgs + ["kitchen"]:
        plugin, pdir = place[p]
        b, why, n = check(v, pdir, os.path.join(LIFT, "bridges", plugin, p, "ontology.yaml"))
        if b.get("plugin") != plugin.replace("kitchen-plugin", "kitchen"):
            why.append(f"the bridge names plugin '{b.get('plugin')}', it is filed under '{plugin}'")
        bridges[p] = b
        for k in tot:
            tot[k] += n[k]
        print(f"{plugin:17}{p:13}{n['verbs']:>6}{n['offered']:>9}{n['own']:>9}{n['refusing']:>10}{n['reasons']:>15}  " + ("accepted" if not why else "REFUSED: " + "; ".join(why)))
    print(f"{'all':30}{tot['verbs']:>6}{tot['offered']:>9}{tot['own']:>9}")

    print("\n== can the link always tell who carries an act out?")
    seen, clash = {}, []
    for p, b in bridges.items():
        for o in b.get("offers") or []:
            key = (o["act"], o["class"], tuple(sorted((o.get("where") or {}).items())))
            if key in seen:
                clash.append(f"{key} offered by {seen[key]} and {p}")
            seen[key] = p
    print(f"{len(seen)} offers; two for the same act, class and condition: {len(clash)}" + ("".join("\n  " + c for c in clash)))
    by = {}
    for (a, c, w), p in seen.items():
        by.setdefault((a, c), []).append((p, dict(w)))
    multi = {k: x for k, x in by.items() if len(x) > 1}
    print(f"act and class pairs with more than one offer, told apart by the frame: {len(multi)}")
    for (a, c), x in sorted(multi.items()):
        print(f"  {a} on a {c}: " + "; ".join(f"{p} {w or '(no condition: the default)'}" for p, w in x))

    print("\n== no certified image changes when the bridges are added (each plugin built from its own repository)")
    for plugin, (rel, ds) in OWNERS.items():
        root = os.path.join(tmp, "repo-" + plugin)
        sh("cp", "-rL", os.path.join(RC, rel), root)     # -L: the plugin's shared/ and iface/ links are followed
        for junk in ("build", ".metis"):
            shutil.rmtree(os.path.join(root, junk), ignore_errors=True)
        for d in ds:
            shutil.rmtree(os.path.join(root, d, "build"), ignore_errors=True)
        before = {d: image(root, "--link", d) for d in ds}
        for d in ds:
            shutil.copy(os.path.join(LIFT, "bridges", place[d][0], d, "ontology.yaml"), os.path.join(root, d, "ontology.yaml"))
            shutil.rmtree(os.path.join(root, d, "build"), ignore_errors=True)
        after = {d: image(root, "--link", d) for d in ds}
        gf = os.path.join(RC, rel, "images.golden")
        golden = dict(re.findall(r"^image (\w+) (v-\w+)", open(gf).read(), re.M)) if os.path.exists(gf) else {}
        for d in ds:
            g = golden.get(d)
            print(f"{plugin:17}{d:13}{after[d]:16}" + ("same with and without its bridge" if before[d] == after[d] and after[d] != "FAILED" else "CHANGED BY THE BRIDGE") +
                  ("; as its golden pins" if g == after[d] else f"; its golden says {g}: DIFFERS" if g else "; no golden of its own in that repository"))
    dev = os.path.join(tmp, "devices")
    sh("cp", "-rL", os.path.join(RC, "nina-narratives", "devices"), dev)
    for junk in ("build", ".metis"):
        shutil.rmtree(os.path.join(dev, junk), ignore_errors=True)
    whole0 = image(dev, "build", ".")
    for p in pkgs:
        shutil.copy(os.path.join(LIFT, "bridges", place[p][0], p, "ontology.yaml"), os.path.join(dev, p, "ontology.yaml"))
    shutil.rmtree(os.path.join(dev, "build"), ignore_errors=True)
    whole1 = image(dev, "build", ".")
    whole_golden = open(os.path.join(RC, "nina-narratives", "devices", "image.golden")).read().strip()
    print(f"the home composition (nina-narratives devices): {whole1}; the same without the bridges: {whole0 == whole1}; its golden says {whole_golden}: {'as pinned' if whole_golden.endswith(whole1[2:]) else 'DIFFERS'}")
    shutil.rmtree(tmp)


if __name__ == "__main__":
    main()
