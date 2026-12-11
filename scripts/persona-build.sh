#!/usr/bin/env bash
# persona-build.sh: build Nina the persona (nina-live) and what she is made of: her voice (fsttm-live, a
# Go module pinned in go.mod; its checkout for the radar), the Metis compiler and its repos. Nothing of a
# home here: no Home Assistant, no dashboards, no kiosk, no service restarted. A machine's update
# (nina/machine-update: Pascal) calls this, then builds her binary and restarts her.
#
#   scripts/persona-build.sh            build what is checked out
#   scripts/persona-build.sh --pull     pull the persona's repos first (fast-forward only)
#
#   REPO_ROOT   where the repos are checked out side by side (default: this repo's parent)
#   METISC      the Metis compiler (default: metis-lang's, built here when missing or moved)
# Prints "persona: built <nina-live commit>" last; exits non-zero on any failure (the build's image
# check included: catalog/domains/image.golden).
set -euo pipefail
R=${REPO_ROOT:-$(cd "$(dirname "$0")/../.." && pwd)}
export PATH=/usr/local/go/bin:$PATH   # GOTOOLCHAIN as the machine has it: auto fetches the go.mod release where the installed Go is older (Pascal: 1.22)
# -mod=mod, unless a go.work governs the checkout: there go refuses it ("-mod may only be set to readonly or vendor";
# pascal-main has one, 2026-12-11)
if [ -z "${GOFLAGS+x}" ]; then
  w=$(cd "$R/nina-live" && GOFLAGS= go env GOWORK 2>/dev/null || true)
  if [ -n "$w" ] && [ "$w" != off ]; then GOFLAGS=-mod=readonly; else GOFLAGS=-mod=mod; fi
fi
export GOFLAGS
PULL=0; [ "${1:-}" = "--pull" ] && PULL=1

# the persona's repos: nina-live itself, her rules (nina-narratives), her voice, and Metis (the compiler, its runtime and agent)
REPOS="nina-live nina-narratives nina-household-plugin nina-ha-plugin nina-google-plugin fsttm-live perotheia-packages/metis-lang
       perotheia-packages/metis-loop perotheia-packages/metis-agent perotheia-packages/metis-worlds"
# her rules are nina-narratives' (catalog/domains links to ../../nina-narratives/devices since the redesign's
# step 2): a machine installed before it gets the clone here
[ -d "$R/nina-narratives/.git" ] || git clone -q https://github.com/nina-ai-dev/nina-narratives.git "$R/nina-narratives"
# her plugins' packages (nina-narratives devices/<pkg> links ../../<plugin>/domains/<pkg> since 2026-11-28): beside it
for p in nina-household-plugin nina-ha-plugin nina-google-plugin; do   # Household: the home's interface and map (2026-12-05)
  [ -d "$R/$p/.git" ] || git clone -q "https://github.com/nina-ai-dev/$p.git" "$R/$p"
done
moved=""
if [ "$PULL" = 1 ]; then
  for d in $REPOS; do
    [ -d "$R/$d/.git" ] || { echo "persona: no checkout $R/$d" >&2; exit 1; }
    before=$(git -C "$R/$d" rev-parse HEAD)
    git -C "$R/$d" pull -q --ff-only
    after=$(git -C "$R/$d" rev-parse HEAD)
    [ "$before" != "$after" ] && moved="$moved $d"
    printf '%-34s %s%s\n' "$d" "${after:0:7}" "$([ "$before" != "$after" ] && echo "  (was ${before:0:7})")"
  done
fi

M=$R/perotheia-packages/metis-lang/src
if [ -z "${METISC:-}" ]; then
  # always make: incremental (a no-op when metisc is newer than its sources), and a metis-lang pulled some other
  # way (not --pull here) gets its compiler too (2026-11-28: a stale metisc refused the composition's person: kinds)
  echo "== metisc"; make -s -C "$M" metisc
  METISC=$M/metisc
fi

echo "== nina (the composition's image, the persona compiled; bin/nina: packaging/tree.sh, or nina/machine-update)"
(cd "$R/nina-live" && METISC="$METISC" ./build.sh)
echo "== the radar (fsttm-live cmd/radar: her presence sensor)"
(cd "$R/fsttm-live" && go build -o bin/radar ./cmd/radar)
echo "persona: built $(git -C "$R/nina-live" rev-parse --short HEAD)"
