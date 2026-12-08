#!/usr/bin/env python3
"""slopcore.py: a slopcore.fun model's character file and references, from its plain JSON (no MCP needed).

  python3 -I slopcore.py list                    the cast: id, tagline
  python3 -I slopcore.py get model-03 DIR        DIR/character.json, DIR/refs/<file> (refOrder first), DIR/refs/index.md
"""
import json, os, sys, urllib.request
BASE = "https://slopcore.fun"
def fetch(path): return urllib.request.urlopen(urllib.request.Request(BASE + path, headers={"User-Agent": "persona-heads"}), timeout=60).read()
if sys.argv[1] == "list":
    for m in json.loads(fetch("/cast/index.json"))["models"]:
        print(m["id"], "-", m["tagline"])
    sys.exit()
mid, out = sys.argv[2], sys.argv[3]
c = json.loads(fetch(f"/cast/{mid}/character.json"))
os.makedirs(os.path.join(out, "refs"), exist_ok=True)
json.dump(c, open(os.path.join(out, "character.json"), "w"), indent=1)
idx = ["| file | view | url |", "|---|---|---|"]
refs = [{"view": "SHEET", "url": c["sheet"]}] + c.get("references", [])
for r in refs:
    f = os.path.basename(r["url"]); open(os.path.join(out, "refs", f), "wb").write(fetch(r["url"]))
    idx.append(f"| {f} | {r['view']} | {BASE}{r['url']} |")
open(os.path.join(out, "refs", "index.md"), "w").write("\n".join(idx) + "\n\nrefOrder (attach in this order): " + ", ".join(os.path.basename(u) for u in c.get("refOrder", [])) + "\n")
print(f"{mid}: {len(refs)} images, license: {c.get('license')}")
