"""List callback variants without calling a backend. REPO_ROOT is the installation's repo root."""
import csv
import os
import sys
from pathlib import Path

import yaml

root = Path(os.environ["REPO_ROOT"])
sys.path.insert(0, str(root / "nina-narratives/ontology"))
import ports  # noqa: E402


def load(path):
    return yaml.safe_load(path.read_text())


out = csv.writer(sys.stdout)
out.writerow(("surface", "callback", "variant", "effect", "target", "receipt"))
for plugin, path in (("google", "ontology.yaml"), ("ha", "ontology/services.yaml")):
    model = load(root / f"nina-{plugin}-plugin" / path)
    for name, binding in model["callbacks"].items():
        for variant, row in binding.get("variants", {"*": binding}).items():
            op = model["operations"].get(row.get("operation"), {})
            effect = row.get("effect", op.get("effect"))
            assert effect, (name, variant)
            out.writerow(("process", name, variant, effect if effect == "read" else "write",
                          (model["scope"], row["target"]), row["receipt"]))

devices = root / "nina-narratives/devices"
for path in sorted(devices.glob("*/intent.yaml")):
    # Preserve ON and OFF as verb names.
    spec = yaml.load(path.read_text(), Loader=yaml.BaseLoader)
    meanings = ports.read(path.parent) if path.with_name("port.rows").exists() else {}
    for verb in spec["verbs"]:
        name = verb["verb"]
        offer = (meanings.get("offers") or {}).get(name, {})
        read = name == "QUERY" and path.parent.name == "comfort"
        out.writerow(("card", "home_" + path.parent.name, name, "read" if read else "write",
                      offer.get("class", path.parent.name), "member outcome"))

for surface, effect, names in [
    ("live/task", "read", "lists calendar weather recall surprised narrate memory/LAST memory/LIKES"),
    ("live/task", "write", "screen add_photos delegate memory/KEEP memory/TELL keep_in_mind"),
    ("live", "read", "director/status director/help"),
    ("live", "write", "director/route attended"),
    ("process", "read", "nina_home_discover nina_home_read nina_home_albums nina_home_agenda/items nina_home_host/name nina_home_host/her_mood nina_plugin_test nina_videos_search nina_videos_playlist nina_photos_picking whatsapp_read"),
    ("process", "write", "nina_home_wire nina_home_do nina_home_music nina_home_agenda/create_event nina_home_agenda/add_item nina_home_agenda/remove_item nina_home_host/tick nina_home_host/event nina_home_host/set_moods nina_home_publish nina_photos_new nina_photos_copy"),
    ("panel", "read", "weather_series plugin_test"),
    ("panel", "write", "plugin_call plugin_task plugin_changed plugin_event observe home_event home_line home_observed home_presence music music_play pick_photos stage_audio backup_now backup_restore narration presence program setup plugin_market_add plugin_market_remove plugin_market_update plugin_install plugin_uninstall plugin_refresh plugin_restart plugin_config name persona task_models temperament whatsapp_show whatsapp_link whatsapp_unlink whatsapp_refresh talk wake sleep stop mic voice louder quieter sample bubble_here bubble_reset ui type say note"),
]:
    for value in names.split():
        name, _, variant = value.partition("/")
        out.writerow((surface, name, variant or "*", effect, surface, "callback result"))
