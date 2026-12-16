#!/usr/bin/env python3
"""claudia's live suite on the localhost harness (office.sh FAKEHA=1 DESK=fake): each case's setup on the invented
home, its lines spoken by wake-cycle into her remote microphone (silent), then what she heard, her tools (with their
arguments and results), her replies, and what reached the invented Home Assistant and desk. One JSON row a case.

    suite.py OUT.jsonl [case-id ...]
"""
import json, sqlite3, subprocess, sys, time, urllib.request

import os
# the harness's home (office.sh DIR), its tree (REPO_ROOT) and fsttm-live's wake-cycle, from the environment
HOME_DIR = os.environ["DIR"]
DB = HOME_DIR + "/.local/share/nina/nina.db"
PANEL = "http://127.0.0.1:18871"
HA = "http://127.0.0.1:" + os.environ.get("FAKEHA_PORT", "18893")
WAKE = os.environ.get("WAKE_CYCLE", os.path.expanduser("~/repo/fsttm-live/bin/wake-cycle"))
LIVE = os.environ["REPO_ROOT"] + "/nina-live"


def ha_set(entity, state="", attributes=None):
    body = json.dumps({"entity": entity, "state": state, "attributes": attributes or {}}).encode()
    urllib.request.urlopen(urllib.request.Request(HA + "/fake/set", body, {"Content-Type": "application/json"}), timeout=5).read()


def ha_log():
    return [l for l in urllib.request.urlopen(HA + "/fake/log", timeout=5).read().decode().splitlines() if "weather/" not in l]


def ha_state(entity):
    return json.loads(subprocess.run(["curl", "-s", HA + "/api/states/" + entity, "-H",
                                      "Authorization: Bearer " + open(HOME_DIR + "/fakeha.token").read().strip()],
                                     capture_output=True, text=True).stdout)


def desk_trace():
    r = subprocess.run(["bash", LIVE + "/scripts/harness/office.sh", "desk", "trace"], capture_output=True, text=True,
                       env={"DIR": HOME_DIR, "PATH": "/usr/bin:/bin:/usr/local/bin"})
    return r.stdout.strip()


def maxseq():
    c = sqlite3.connect("file:%s?mode=ro" % DB, uri=True)
    return c.execute("select coalesce(max(seq),0) from events").fetchone()[0]


def events(since):
    c = sqlite3.connect("file:%s?mode=ro" % DB, uri=True)
    out = []
    for seq, stream, kind, data in c.execute("select seq, stream, kind, data from events where seq > ? order by seq", (since,)):
        try:
            d = json.loads(data)
        except Exception:
            d = {}
        if kind == "heard" and not d.get("tentative"):
            out.append(("heard", d.get("text")))
        elif kind == "tool":
            r = d.get("result")
            r = r.get("text") or r.get("status") if isinstance(r, dict) else r
            out.append(("tool", "%s %s -> %s" % (d.get("name"), json.dumps(d.get("args"), ensure_ascii=False), str(r)[:220])))
        elif kind == "reply_done":
            out.append(("reply", d.get("said")))
        elif kind in ("no_reply", "silent_after_tool", "ears_refusal"):
            out.append((kind, json.dumps(d)[:160]))
        elif stream == "ontology" and kind == "gate" and d.get("what") in ("refused", "barred", "denied", "held"):
            out.append(("gate", json.dumps(d)[:220]))
        elif kind in ("suggest", "advice", "notice", "card", "told") or (stream == "attention" and kind == "told"):
            out.append((stream + "." + kind, json.dumps(d, ensure_ascii=False)[:260]))
    return out


def speak(lines):
    f = HOME_DIR + "/wc-case.txt"
    open(f, "w").write("\n".join(lines) + "\n")
    r = subprocess.run(["timeout", "300", WAKE, "-panel", PANEL, "-script", f], capture_output=True, text=True)
    return r.stdout.strip().splitlines()[-1:] if r.stdout else [r.stderr[-200:]]


def run(case):
    ha_log()
    for s in case.get("setup", []):
        ha_set(*s)
    if case.get("setup"):
        time.sleep(case.get("settle", 4))
    since = maxseq()
    tail = speak(case["say"])
    time.sleep(case.get("after", 3))
    row = {"id": case["id"], "what": case["what"], "said": case["say"], "events": events(since), "ha": ha_log(),
           "wake": tail}
    for e in case.get("read", []):
        st = ha_state(e)
        row.setdefault("state", {})[e] = [st.get("state"), {k: v for k, v in st.get("attributes", {}).items() if k in ("brightness", "preset_mode", "volume_level")}]
    if case.get("desk"):
        row["desk"] = desk_trace()[-1500:]
    return row


if __name__ == "__main__":
    cases = json.load(open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "cases.json")))
    want = set(sys.argv[2:])
    with open(sys.argv[1], "a") as out:
        for c in cases:
            if want and c["id"] not in want:
                continue
            row = run(c)
            out.write(json.dumps(row, ensure_ascii=False) + "\n")
            out.flush()
            print("==", c["id"], c["what"])
            for k, v in row["events"]:
                print("   %-8s %s" % (k, v))
            print("   ha:", row["ha"], "state:", row.get("state", ""))
            if row.get("desk"):
                print("   desk:", row["desk"][-600:])
