#!/usr/bin/env bash
# docker/smoke.sh IMAGE [PLUGIN...]: the persona's smoke test, with no key, so no model is ever called.
# 1. alone, on a network with no way out: she starts in her setup mode and stays up, her panel, screens and setup answer;
# 2. a restart on the same /data keeps her memory;
# 3. each PLUGIN installed from the marketplace into the running container (this needs the network), then a restart:
#    she comes up with it and lists it. What an install brings today is the plugin's manifest and cards; its rules
#    and its Go part are not loaded by an install (the release notes say so).
set -euo pipefail
IMG=${1:?smoke.sh IMAGE [PLUGIN...]}; shift
ID=nina-smoke-$$; NET=$ID-net; VOL=$ID-data; OK=0
clean() { [ "$OK" = 1 ] || { echo "--- her log"; docker logs "$ID" 2>&1 | tail -25; }; docker rm -f "$ID" >/dev/null 2>&1 || true; docker volume rm "$VOL" >/dev/null 2>&1 || true; docker network rm "$NET" >/dev/null 2>&1 || true; }
trap clean EXIT
fail() { echo "FAIL: $*" >&2; exit 1; }
start() { # the network: $1
  docker rm -f "$ID" >/dev/null 2>&1 || true
  docker run -d --name "$ID" --network "$1" --read-only --tmpfs /tmp --cap-drop ALL --security-opt no-new-privileges -v "$VOL":/data "$IMG" >/dev/null
  IP=$(docker inspect "$ID" --format "{{(index .NetworkSettings.Networks \"$1\").IPAddress}}")
  for _ in $(seq 1 40); do curl -fsS -m 2 -o /dev/null "http://$IP:8770/api/state" 2>/dev/null && return 0; [ "$(docker inspect "$ID" --format '{{.State.Running}}')" = true ] || fail "she stopped"; sleep 0.5; done
  fail "her panel did not answer in 20 s"
}
page() { c=$(curl -s -m 5 -o /dev/null -w '%{http_code}' "http://$IP:8770$1"); [ "$c" = 200 ] || fail "$1: $c"; echo "ok: $1"; }
docker network create --internal "$NET" >/dev/null; docker volume create "$VOL" >/dev/null
[ "$(docker run --rm --entrypoint id "$IMG" -u)" = 10001 ] || fail "she runs as another user"
start "$NET"
docker exec "$ID" bash -c 'timeout 3 bash -c "exec 3<>/dev/tcp/1.1.1.1/443"' 2>/dev/null && fail "the network has a way out" || echo "ok: the network has no way out"
for p in /api/state /nina/shell.html /nina/setup.html /nina/nina-card.js; do page "$p"; done
sleep 12; [ "$(docker inspect "$ID" --format '{{.State.Running}} {{.RestartCount}}')" = "true 0" ] || fail "she did not stay up with no key and no network"
echo "ok: up with no key and no network"
# with no key she is in her setup mode (since v0.6.0): her panel and her guided setup only; no tasks, so no model
curl -fsS -m 5 "http://$IP:8770/api/state" | python3 -c '
import json, sys
s = json.load(sys.stdin)["facts"]["settings"]
m = s.get("task_models") or {}
assert s.get("setup") and not m.get("active"), {"setup": s.get("setup"), "task_models": m}
print("ok: her setup mode with no key: the guide is there, no task model is on")' || fail "with no key she is not in her setup mode, or a task model is on"
docker logs "$ID" 2>&1 | grep -q 'composed true' || fail "her rules are not composed"
docker exec "$ID" test -s /data/nina.db || fail "no memory in /data"
docker exec "$ID" sh -c 'touch /opt/nina/x 2>/dev/null' && fail "/opt/nina can be written" || echo "ok: /opt/nina cannot be written"
start "$NET"; docker logs "$ID" 2>&1 | grep -E 'the world rebuilt from .* [1-9][0-9]* events|the world rebuilt from snapshot [1-9]' >/dev/null || fail "a restart does not rebuild her world from her memory"
echo "ok: a restart keeps her memory"
if [ $# -gt 0 ]; then
  docker rm -f "$ID" >/dev/null; start bridge
  for p in "$@"; do docker exec "$ID" nina-plugin install "$p" || fail "installing $p"; done
  start "$NET"
  L=$(docker exec "$ID" nina-plugin list)
  for p in "$@"; do grep -q "${p%@*}" <<<"$L" || fail "$p is not listed after a restart"; echo "ok: $p installed after the build, and she starts with it (manifest and cards)"; done
  page /api/state
fi
OK=1; echo "SMOKE: pass"
