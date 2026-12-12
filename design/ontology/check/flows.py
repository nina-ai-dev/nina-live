#!/usr/bin/env python3
"""Three data flows compared on the kitchen prototype (a design check; no model runs, no Go).

  through   every request goes through the director, which admits it, then to the specialist
  context   the first request of a kind sets the director's context; later ones go straight to the specialist
  copy      a person's request goes straight to the specialist; the director gets a copy of what was done

In all three, a request that does not come from a person (a plugin's, the model's proposal, the director's own) is
admitted by the director first. Reports are turned into requests either by the plugin's bridge (asks:) or by the
model in the next time slot; the model is a scripted stand-in here (PROPOSALS), counted as one model turn each.

    METISC=… check/flows.py > check/flows-results.txt
"""
import os, re, shutil, sys, tempfile
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import kitchen as K

# the stand-in for the model: what it proposes on reading a report (a proposal, never a decision)
PROPOSALS = {"lacking": ("add", "consumable"), "wait_begun": ("start", "timer")}


class Flow(K.Link):
    def __init__(self, root, flow, proposer):
        super().__init__(root)
        self.flow, self.proposer = flow, proposer
        self.director = K.Prog(self.director.llp)          # keeps what it has observed
        self.barred = set(K.facts(self.cap, "barred"))
        self.hers = {c for (c,) in K.facts(self.cap, "hers")}
        self.n = dict(director=0, specialist=0, model=0, observed=0)
        self.context, self.inbox, self.trace = set(), [], []

    def say(self, who, text):
        self.trace.append(f"{who}: {text}")

    def dbeat(self, *atoms):
        self.n["director"] += 1
        fired, st = self.director.beat(*atoms)
        out = [a for a in list(self.director.state) if a.startswith(("propose(", "to_timers(", "to_lists(", "turned_away("))]
        for a in list(atoms) + out:
            self.director.take(a)
        return fired, out

    # the director decides
    def gate(self, act, cls, role, frame):
        fired, out = self.dbeat(f"asked({act},{cls})", f"acting({role})")
        if any(o.startswith("turned_away") for o in out):
            return ("declined", "not_allowed")
        if not out:
            return ("declined", "cannot")
        return self.carry(act, cls, frame)

    # to whoever carries it out: her own member, or the one plugin whose bridge offers it
    def carry(self, act, cls, frame):
        self.n["specialist"] += 1
        if cls == "timer":
            self.timers.beat(f"to_timers({act})")
            self.timers.take("set")
            return ("confirmed", None)
        if cls == "consumable":
            item = frame.get("item")
            self.lists.beat(f"to_lists({act})", "listed" if item in self.shopping else "unlisted")
            for a in ("listed", "unlisted"):
                self.lists.take(a)
            if self.lists.take("added"):
                self.shopping.append(item)
            return ("declined", "already") if self.lists.take("there") else ("confirmed", None)
        who = [(n, o) for n, b in self.plugins.items() for o in b["offers"] if o["act"] == act and o["class"] == cls]
        if not who:
            return ("declined", "no_plugin")
        return self.call(who[0][0], who[0][1]["intent"], frame)

    def observe(self, act, cls):
        self.n["observed"] += 1
        self.dbeat(f"noted({act},{cls})")

    # a person's request
    def person(self, act, cls, role, frame):
        if self.flow == "through":
            r = self.gate(act, cls, role, frame)
        elif self.flow == "context":
            if cls not in self.context:
                r = self.gate(act, cls, role, frame)
                if r[0] == "confirmed":
                    self.context.add(cls)
            else:
                r = self.carry(act, cls, frame)
        else:  # copy: who may ask is a table lookup at the port, before either copy is made
            if (role, act) in self.barred:
                return ("declined", "not_allowed")
            r = self.carry(act, cls, frame)
        if r[0] == "confirmed" and self.flow != "context":
            self.observe(act, cls)
        return r

    # a plugin's own verb, by its card (never through the director in any flow)
    def card(self, verb, frame):
        self.n["specialist"] += 1
        return self.call("kitchen", verb, frame)

    # a plugin's intent; its reports go to the bridge's asks, or wait for the model
    def call(self, name, verb, frame, via=""):
        b = self.plugins[name]; p = b["_p"]
        if verb == "COOK":
            self.recipe = frame.get("recipe")
        steps = K.RECIPES.get(getattr(self, "recipe", None))
        reads = ["known" if K.RECIPES.get(frame.get("recipe", getattr(self, "recipe", None))) else "unknown"]
        if steps and getattr(self, "at", -1) >= 0 and self.at < len(steps):
            reads.append(f"step_is({steps[self.at][0]})")
        fired, st = p.beat("ask_kitchen", b["_verbs"][verb], *reads)
        for r in reads + ["ask_kitchen", b["_verbs"][verb]]:
            p.take(r)
        outcome = next((k for k in st if k.startswith(("done(", "refused("))), None)
        if outcome:
            p.take(outcome)
        if verb == "COOK" and outcome and outcome.startswith("done"):
            self.at = -1
        if p.take("advanced"):
            self.at += 1
        p.take("finished")
        for a in b.get("asks") or []:
            if p.take(a["when"]):
                if self.proposer == "bridge":
                    self.gate(a["act"], a["class"], "agent", dict(frame))
                else:
                    self.inbox.append((a["when"], dict(frame)))     # a note for the model, read in the next slot
        if outcome is None or outcome.startswith("refused"):
            return ("declined", (b.get("reasons") or {}).get(fired[-1] if fired else "", "cannot"))
        return ("confirmed", None)

    def next_slot(self, wrong=None):
        """The model reads its notes and proposes; the director decides."""
        out = []
        for when, frame in self.inbox:
            self.n["model"] += 1
            act, cls = wrong or PROPOSALS[when]
            out.append((when, act, cls, self.gate(act, cls, "agent", frame)))
        self.inbox = []
        return out

    def timer_due(self):
        self.timers.beat("due")
        if not self.timers.take("rang"):
            return None
        fired, out = self.dbeat("timer_rang")
        self.director.take("timer_rang")
        if "propose(resume,procedure)" in out:           # the director's own conclusion, from what it observed
            return self.carry("resume", "procedure", {})
        return ("nobody", None)

    def phase(self):
        p = self.plugins["kitchen"]["_p"]
        return next(k for k in ("idle", "gathering", "cooking", "holding") if p.state[k])


def evening(root, flow, proposer, wrong=None):
    L = Flow(root, flow, proposer)
    kd = os.path.join(root, "plugins", "kitchen", "domains", "kitchen")
    assert not L.install(kd)
    r = {}
    L.person("start", "procedure", "owner", {"recipe": "pancakes"})
    L.card("LACK", {"item": "eggs"})
    if proposer == "model":
        r["proposals"] = L.next_slot(wrong)
    r["eggs listed"] = "eggs" in L.shopping
    L.card("READY", {})
    L.person("next", "procedure", "owner", {})
    L.person("next", "procedure", "owner", {})          # the step that must rest
    if proposer == "model":
        L.next_slot()
    r["timer started"] = L.timers.state["counting"] == 1
    r["next while resting"] = L.person("next", "procedure", "owner", {})
    r["visitor stop"] = L.person("stop", "procedure", "visitor", {})
    r["visitor stopped it"] = L.phase() == "idle"
    r["after the ring"] = L.timer_due()
    r["resumed"] = L.phase() == "cooking"
    r.update(L.n)
    r["engaged"] = "engaged(procedure)" in L.director.state
    return r


def main():
    tmp = tempfile.mkdtemp(); root = os.path.join(tmp, "k"); shutil.copytree(K.SRC, root)
    yn = lambda b: "yes" if b else "NO"
    rows = [("through", "bridge"), ("context", "bridge"), ("copy", "bridge"), ("copy", "model")]
    res = {r: evening(root, *r) for r in rows}
    print("== the same evening under each flow (reports turned into requests by: bridge | model)")
    print(f"{'':34}" + "".join(f"{f + ' / ' + p:19}" for f, p in rows))
    for label, f in (("director beats", lambda r: r["director"]), ("specialist beats", lambda r: r["specialist"]), ("model turns for reports", lambda r: r["model"]),
                     ("what the director observed", lambda r: r["observed"]), ("eggs reach her list", lambda r: yn(r["eggs listed"])),
                     ("a timer starts for the rest", lambda r: yn(r["timer started"])), ("a visitor's stop is refused", lambda r: yn(r["visitor stop"][0] == "declined" and not r["visitor stopped it"])),
                     ("the director knows a recipe is on", lambda r: yn(r["engaged"])), ("the ring resumes the recipe", lambda r: yn(r["resumed"]))):
        print(f"{label:34}" + "".join(f"{str(f(res[r])):19}" for r in rows))
    print("\n== the model proposes; the director decides (copy / model)")
    ok = evening(root, "copy", "model")
    print("a sound proposal:", "; ".join(f"on '{w}' it proposes {a} on a {c} -> {o[0]}" for w, a, c, o in ok["proposals"]))
    for label, wrong in (("an act a plugin or model may not ask", ("remove", "consumable")), ("an act that does not apply", ("add", "procedure"))):
        bad = evening(root, "copy", "model", wrong)
        w, a, c, o = bad["proposals"][0]
        print(f"{label}: it proposes {a} on a {c} -> {o[0]} ({o[1]}); eggs on her list: {yn(bad['eggs listed'])}")
    shutil.rmtree(tmp)


if __name__ == "__main__":
    main()
