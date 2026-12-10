#!/usr/bin/env bash
# packaging/deb/build.sh OPT ARCH VERSION OUT: nina-core_VERSION_ARCH.deb from packaging/tree.sh's /opt/nina tree (OPT),
# with this folder's start script, user unit and desktop settings. dpkg-deb only.
set -euo pipefail
OPT=${1:?OPT}; ARCH=${2:?ARCH (amd64, arm64)}; VERSION=${3:?VERSION}; OUT=${4:?OUT}
HERE=$(cd "$(dirname "$0")" && pwd)
[ -x "$OPT/bin/nina" ] && [ -x "$OPT/bin/nina-radard" ] && [ -d "$OPT/catalog" ] || { echo "build.sh: $OPT is not her /opt/nina tree" >&2; exit 1; }
R=$(mktemp -d); trap 'rm -rf "$R"' EXIT
mkdir -p "$R/opt" "$R/usr/bin" "$R/usr/lib/systemd/user" "$R/DEBIAN"
cp -a "$OPT" "$R/opt/nina"
install -m 755 "$HERE/nina-start" "$R/opt/nina/bin/nina-start"
install -m 755 "$HERE/nina-radard-start" "$R/opt/nina/bin/nina-radard-start"
install -d "$R/opt/nina/etc/desktop"
install -m 644 "$HERE/nina.yaml" "$HERE/dialogue.yaml" "$R/opt/nina/etc/desktop/"
# NINA_SIGNIN_JSON: Nina's own Desktop sign-in client's JSON (the release's CI secret NINA_SIGNIN_DESKTOP_JSON; never
# committed); nina-start gives each account its copy. Unset: a package without it (her setup asks for the person's own)
if [ -n "${NINA_SIGNIN_JSON:-}" ]; then
  python3 - "$NINA_SIGNIN_JSON" <<'P' || { echo "build.sh: NINA_SIGNIN_JSON is not Nina's Desktop sign-in client" >&2; exit 1; }
import json, sys
c = json.load(open(sys.argv[1]))["installed"]
assert c["client_id"].startswith("398407533654-") and c.get("client_secret")
P
  install -m 644 "$NINA_SIGNIN_JSON" "$R/opt/nina/etc/nina-signin-desktop.json"
  echo "build.sh: with Nina's sign-in client"
else
  echo "build.sh: no NINA_SIGNIN_JSON: no Nina sign-in client in this package" >&2
fi
install -m 644 "$HERE/nina.service" "$R/usr/lib/systemd/user/nina.service"
install -m 644 "$HERE/nina-radard.service" "$R/usr/lib/systemd/user/nina-radard.service"
ln -s /opt/nina/bin/nina "$R/usr/bin/nina"
ln -s /opt/nina/bin/nina-plugin "$R/usr/bin/nina-plugin"
ln -s /opt/nina/bin/nina-radard "$R/usr/bin/nina-radard"
install -m 755 "$HERE/postinst" "$HERE/prerm" "$HERE/postrm" "$R/DEBIAN/"
size=$(du -sk "$R" | cut -f1)
cat > "$R/DEBIAN/control" <<C
Package: nina-core
Version: $VERSION
Architecture: $ARCH
Maintainer: nina-ai-dev <https://github.com/nina-ai-dev>
Section: misc
Priority: optional
Installed-Size: $size
Depends: ca-certificates, libstdc++6, tzdata, pulseaudio-utils, init-system-helpers (>= 1.50)
Recommends: mpd
Homepage: https://github.com/nina-ai-dev/nina-live
Description: Nina, a home and office companion (her core)
 Her voice, her rules and her panel, run in each account as a systemd user
 service. Her settings, keys, memory and plugins are the account's own
 (~/.config/nina, ~/.local/share/nina); the package never holds any.
C
if grep -rIlE 'AIza[0-9A-Za-z_-]{30}|sk-or-v1-[0-9a-f]{20}|-----BEGIN [A-Z ]*PRIVATE KEY' "$R"; then echo "build.sh: a key is in the package" >&2; exit 1; fi
chmod -R u+rwX,go+rX,go-w "$R"
mkdir -p "$OUT"
dpkg-deb --root-owner-group -Zxz --build "$R" "$OUT/nina-core_${VERSION}_${ARCH}.deb" >/dev/null
echo "$OUT/nina-core_${VERSION}_${ARCH}.deb"
