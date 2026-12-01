#!/usr/bin/env python3
"""The kitchen prototype's check (a design check, not runtime code). Two images built apart: Nina's persona (the
director with the ontology's first level, her own timers and lists) and a kitchen plugin. This script plays the Go
link between them: it keeps each program's state from beat to beat, the frames (which recipe, which item, what a
timer is for), and translates through the plugin's bridge in both directions.

    METISC=… check/kitchen.py > check/kitchen-results.txt
"""
import os, re, shutil, subprocess, tempfile
from collections import Counter
import yaml

HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "llp", "kitchen")
METISC = os.environ.get("METISC", os.path.expanduser("~/repo/pascal-main/perotheia-packages/metis-lang/src/metisc"))
REASONS = ["already", "cannot", "unreachable", "not_allowed", "unconfirmed", "no_plugin", "ambiguous"]  # the link's own


def sh(*a, cwd=None):
    return subprocess.run(a, cwd=cwd, capture_output=True, text=True).stdout


class Prog:
    """One program of an image, its state kept between beats (the runtime's job)."""

    def __init__(self, llp, keep=True):
        self.llp, self.keep, self.state = llp, keep, Counter()
        src = open(llp).read()
        self.base = re.sub(r"^#.*\n", "", src, flags=re.M)
        if keep:
            for a, n in re.findall(r"^#init (\S+) (\d+)", src, re.M):
                self.state[a] += int(n)

    def beat(self, *inits):
        f = os.path.join(os.path.dirname(self.llp), "beat_case.llp")
        st = self.state + Counter(inits) if self.keep else Counter(inits)
        extra = "" if self.keep else "".join(l + "\n" for l in re.findall(r"^#init .*", open(self.llp).read(), re.M))
        open(f, "w").write(self.base + extra + "".join(f"#init {a} {n}\n" for a, n in st.items()) + "#steps 8\n#seeds 1\n")
        out = sh(METISC, "--run", f)
        os.remove(f)
        fired = re.search(r"^T 1 (.*)$", out, re.M)
        final = re.search(r"^F 1 \S+ ?(.*)$", out, re.M)
        now = Counter({k: int(v) for k, v in (x.rsplit(":", 1) for x in (final.group(1).split() if final else []))})
        if self.keep:
            self.state = now
        return [x.split("[")[0] for x in fired.group(1).split()] if fired and fired.group(1) != "-" else [], now

    def take(self, atom):
        """The host retracts a one-beat atom it has acted on."""
        n = self.state.pop(atom, 0)
        return n > 0


def facts(path, name):
    return [tuple(x.strip() for x in m.split(",")) for m in re.findall(rf"^{name}\(([^)]*)\)\.", open(path).read(), re.M)]


def types(path):
    return {n: b.split() for n, b in re.findall(r"^type (\w+) \{([^}]*)\}", open(path).read(), re.M)}


class Link:
    def __init__(self, root):
        p = os.path.join(root, "persona")
        self.cap = os.path.join(p, "shared", "capacity.llp")
        self.director = Prog(os.path.join(p, "director", "director.llp"), keep=False)
        self.timers = Prog(os.path.join(p, "timers", "timers.llp"))
        self.lists = Prog(os.path.join(p, "lists", "lists.llp"))
        self.speaks = {k: " ".join(re.search(r"^catalog (\w+) (\d+)\.", open(os.path.join(p, "onto", k + ".llp")).read(), re.M).groups()) for k in ("vocab", "intent")}
        self.voc = types(self.cap)
        isa = dict(facts(self.cap, "is_a"))
        self.above = lambda c: [c] + (self.above(isa[c]) if c in isa else [])
        self.applies, self.may = set(facts(self.cap, "applies")), set(facts(self.cap, "may"))
        self.plugins, self.shopping, self.timer_for, self.log = {}, [], [], []

    # ── install ──
    def check(self, pdir):
        b = yaml.safe_load(open(os.path.join(pdir, "ontology.yaml")))
        intent = yaml.safe_load(open(os.path.join(pdir, "intent.yaml")))
        src = open(os.path.join(pdir, b["domain"] + ".llp")).read()
        rules, preds = set(re.findall(r"^\s*(\w+) \[\w+\] :", src, re.M)), set(re.findall(r"^pred (\w+)", src, re.M))
        verbs = {m["verb"]: m["atom"] for m in intent["map"]}
        sp = b.get("speaks") or {}
        why = [f"it speaks {k} '{sp.get(k, 'nothing')}', this Nina has '{v}'" for k, v in self.speaks.items() if sp.get(k) != v]
        if not (b.get("offers") or b.get("asks")):
            why.append("it offers nothing and asks nothing: a bridge must do one or the other")
        for kind, role in (("offers", None), ("asks", "agent")):
            for o in b.get(kind) or []:
                a, c = o["act"], o["class"]
                if a not in self.voc["act"]:
                    why.append(f"{kind}: act '{a}' is not in Nina's vocabulary ({' '.join(self.voc['act'])})"); continue
                if c not in self.voc["class"]:
                    why.append(f"{kind}: class '{c}' is not in Nina's vocabulary ({' '.join(self.voc['class'])})"); continue
                if not any((a, k) in self.applies for k in self.above(c)):
                    why.append(f"{kind}: '{a}' does not apply to a {c} in Nina's ontology: her director would never admit it")
                if role and (role, a) not in self.may:
                    why.append(f"asks: a plugin may not ask for '{a}': her director would always turn it away")
                if kind == "offers" and o["intent"] not in verbs:
                    why.append(f"offers: '{a}' maps to intent '{o['intent']}', which the domain does not have")
                if kind == "asks" and o["when"] not in preds:
                    why.append(f"asks: '{o['when']}' is not something the domain produces")
        for v in b.get("own") or []:
            if v not in verbs:
                why.append(f"own: intent '{v}' is not one of the domain's")
        for r, reason in (b.get("reasons") or {}).items():
            if r not in rules:
                why.append(f"reasons: '{r}' is not a rule of the domain")
            elif not re.search(rf"^\s*{r} \[\w+\] :.*-o.*refused\(", src, re.M):
                why.append(f"reasons: '{r}' is not a refusing rule, so it cannot carry a reason")
            if reason not in REASONS:
                why.append(f"reasons: '{reason}' is not one of the link's reasons ({' '.join(REASONS)})")
        b["_verbs"], b["_prog"] = verbs, os.path.join(pdir, b["domain"] + ".llp")
        return b, why

    def install(self, pdir):
        b, why = self.check(pdir)
        if why:
            return why
        b["_p"] = Prog(b["_prog"])
        self.plugins[b["plugin"]] = b
        return []

    def say(self, who, text):
        self.log.append(f"  {who:9}{text}")

    # ── a request that would act: always through the director ──
    def ask(self, act, cls, role, frame, origin="a person"):
        fired, st = self.director.beat(f"asked({act},{cls})", f"acting({role})")
        self.say("director", f"{origin} asks {act} on a {cls} as {role}: {', '.join(fired) or 'no rule admits it'}")
        if f"turned_away({act},{cls})" in st:
            return ("declined", "not_allowed")
        if f"to_timers({act})" in st:
            fired, _ = self.timers.beat(f"to_timers({act})")
            if self.timers.take("set"):
                self.timer_for.append(frame)
            self.say("timers", f"{', '.join(fired)}; running: {self.timers.state['counting']}; frame {frame}")
            return ("confirmed", None)
        if f"to_lists({act})" in st:
            item = frame.get("item")
            fired, st2 = self.lists.beat(f"to_lists({act})", "listed" if item in self.shopping else "unlisted")
            for a in ("listed", "unlisted"):
                self.lists.take(a)
            if self.lists.take("added"):
                self.shopping.append(item)
            already = self.lists.take("there")
            self.say("lists", f"{', '.join(fired)}; the list: {self.shopping}")
            return ("declined", "already") if already else ("confirmed", None)
        if f"propose({act},{cls})" in st:
            who = [(n, o) for n, b in self.plugins.items() for o in b["offers"] if o["act"] == act and cls in self.above(o["class"]) or o["act"] == act and o["class"] == cls]
            if not who:
                self.say("link", f"no installed plugin offers {act} on a {cls}")
                return ("declined", "no_plugin")
            if len(who) > 1:
                return ("declined", "ambiguous")
            name, o = who[0]
            return self.call(name, o["intent"], frame, via=f"bridge: {act} on a {cls} is {name}'s {o['intent']}")
        return ("declined", "cannot")

    # ── a plugin's own intent: its card (the voice), or the bridge ──
    def call(self, name, verb, frame, via="its card"):
        b = self.plugins[name]; p = b["_p"]
        if verb == "COOK":
            self.recipe = frame.get("recipe")
        steps = RECIPES.get(getattr(self, "recipe", None))
        reads = ["known" if RECIPES.get(frame.get("recipe", getattr(self, "recipe", None))) else "unknown"]
        if steps and getattr(self, "at", -1) >= 0 and self.at < len(steps):
            reads.append(f"step_is({steps[self.at][0]})")
        fired, st = p.beat("ask_kitchen", b["_verbs"][verb], *reads)
        for r in reads:
            p.take(r)
        outcome = next((k for k in st if k.startswith(("done(", "refused("))), None)
        if outcome is None:
            self.say(name, f"{verb} ({via}): NO RULE TOOK IT")
            for a in ("ask_kitchen", b["_verbs"][verb]):
                p.take(a)
            return ("declined", "cannot")
        p.take(outcome)
        phase = next(k for k in ("idle", "gathering", "cooking", "holding") if p.state[k])
        self.say(name, f"{verb} ({via}): {', '.join(fired)} -> {outcome}; now {phase}")
        if verb == "COOK" and outcome.startswith("done"):
            self.at = -1
        if p.take("advanced"):
            self.at += 1
            self.say(name, f"step {self.at + 1}: {steps[self.at][1]}")
        p.take("finished")
        for a in b.get("asks") or []:       # what the plugin asks of others, through its bridge and the director
            if p.take(a["when"]):
                fr = dict(frame)
                if a["class"] == "timer":
                    fr = {"minutes": steps[self.at][2], "for": (name, "procedure", self.recipe)}
                self.ask(a["act"], a["class"], "agent", fr, origin=f"{name} ({a['when']})")
        if outcome.startswith("refused"):
            return ("declined", (b.get("reasons") or {}).get(fired[-1], "cannot"))
        return ("confirmed", None)

    def timer_due(self):
        fired, _ = self.timers.beat("due")
        if not self.timers.take("rang"):
            return
        frame = self.timer_for.pop(0)
        self.say("timers", f"{', '.join(fired)}; it was for {frame.get('for')}")
        if frame.get("for"):
            _, cls, _ = frame["for"]
            self.ask("resume", cls, "agent", {}, origin="the timer's frame")


RECIPES = {"pancakes": [("work", "whisk the eggs, milk and flour"), ("wait", "let the batter rest", 20), ("work", "fry each pancake"), ("serve", "serve")]}


def main():
    tmp = tempfile.mkdtemp(); root = os.path.join(tmp, "k"); shutil.copytree(SRC, root)
    kd = os.path.join(root, "plugins", "kitchen", "domains")
    img = lambda d, *a: re.search(r"^image \S+ (v-\w+)", sh(METISC, *a, cwd=d), re.M)
    print("== two images, built apart:", "persona", "built" if img(os.path.join(root, "persona"), "build", ".") else "FAILED", "| kitchen", "built" if img(kd, "--link", "kitchen") else "FAILED")
    L = Link(root)

    def turn(title, f):
        L.log = []
        r = f()
        print(f"\n-- {title}\n" + "\n".join(L.log) + (f"\n  answer   {r[0]}" + (f" ({r[1]})" if r[1] else "") if r else ""))

    print("\n== before the plugin is installed")
    turn('"Let\'s make pancakes" (the voice: start on a procedure)', lambda: L.ask("start", "procedure", "owner", {"recipe": "pancakes"}))
    print("\n== install check: kitchen ->", "; ".join(L.install(os.path.join(kd, "kitchen"))) or "accepted")
    b = L.plugins["kitchen"]
    print("   offers:", ", ".join(f"{o['act']} on a {o['class']}" for o in b["offers"]), "| asks:", ", ".join(f"{a['act']} on a {a['class']}" for a in b["asks"]),
          "| words for the voice:", sum(len(v) for v in b["words"].values()))
    print("\n== one evening")
    turn('"Let\'s make pancakes"', lambda: L.ask("start", "procedure", "owner", {"recipe": "pancakes"}))
    turn('"We have no eggs" (the kitchen\'s own verb, by its card)', lambda: L.call("kitchen", "LACK", {"item": "eggs"}))
    turn('"And no eggs" again', lambda: L.call("kitchen", "LACK", {"item": "eggs"}))
    turn('"OK, I have everything"', lambda: L.call("kitchen", "READY", {}))
    turn('"Next"', lambda: L.ask("next", "procedure", "owner", {}))
    turn('"Next" (while the batter rests)', lambda: L.ask("next", "procedure", "owner", {}))
    turn("a visitor: \"Stop the recipe\"", lambda: L.ask("stop", "procedure", "visitor", {}))
    turn("twenty minutes later: the timer's time comes", lambda: L.timer_due())
    turn('"Next"', lambda: L.ask("next", "procedure", "owner", {}))
    turn('"Next" (the last step)', lambda: L.ask("next", "procedure", "owner", {}))
    turn('"Let\'s make a souffle" (a recipe it does not know)', lambda: L.ask("start", "procedure", "owner", {"recipe": "souffle"}))
    print(f"\nend: the kitchen is {next(k for k in ('idle', 'gathering', 'cooking', 'holding') if b['_p'].state[k])}; timers running {L.timers.state['counting']}; the list {L.shopping}")

    print("\n== bridges refused at install, with the reason")
    def bad(label, edit):
        d = os.path.join(tmp, "bad"); shutil.rmtree(d, ignore_errors=True); shutil.copytree(os.path.join(kd, "kitchen"), d)
        o = yaml.safe_load(open(os.path.join(d, "ontology.yaml"))); edit(o); yaml.safe_dump(o, open(os.path.join(d, "ontology.yaml"), "w"))
        print(f"{label}: " + ("; ".join(L.check(d)[1]) or "ACCEPTED"))
    bad("an act outside her vocabulary", lambda o: o["offers"].append({"act": "bake", "class": "procedure", "intent": "COOK"}))
    bad("an act that does not apply to the class", lambda o: o["offers"].append({"act": "add", "class": "procedure", "intent": "COOK"}))
    bad("asks for what a plugin may not ask", lambda o: o["asks"].append({"when": "finished", "act": "remove", "class": "consumable"}))
    bad("an intent the domain lacks", lambda o: o["offers"][1].update(intent="SKIP"))
    bad("asks on something the domain never produces", lambda o: o["asks"][0].update(when="burnt"))
    bad("a reason on a rule that does not refuse", lambda o: o["reasons"].update(cook="cannot"))
    bad("another vocabulary version", lambda o: o["speaks"].update(vocab="onto_vocab 2"))
    bad("an empty bridge", lambda o: (o.pop("offers"), o.pop("asks")))
    shutil.rmtree(tmp)


if __name__ == "__main__":
    main()
