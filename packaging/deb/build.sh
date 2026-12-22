#!/usr/bin/env bash
# packaging/deb/build.sh OPT ARCH VERSION OUT: nina-ui_VERSION_ARCH.deb, Nina for a Raspberry Pi 4 or a desktop: her core,
# from packaging/tree.sh's /opt/nina tree (OPT), with this folder's start script, user units and settings, and her
# window (her panel in a web view, its tray and kiosk), installed by nina-xdg-integration's packaging/install-window.sh
# from NINA_WINDOW (default: its checkout beside nina-live). One package since nina-split step 7 (the user, 2026-12-22:
# "drop nina-core deb … deliver pri4 target as nina-ui deb - core and webview pannel"): it takes the place of the
# nina-core package (Conflicts, Replaces, Provides) and of the window-only nina-ui up to 0.1.5 (a later version of the
# same package). dpkg-deb only.
set -euo pipefail
OPT=${1:?OPT}; ARCH=${2:?ARCH (amd64, arm64)}; VERSION=${3:?VERSION}; OUT=${4:?OUT}
HERE=$(cd "$(dirname "$0")" && pwd)
WINDOW=${NINA_WINDOW:-$HERE/../../../nina-xdg-integration}
[ -x "$WINDOW/packaging/install-window.sh" ] || { echo "build.sh: no nina-xdg-integration (her window) at $WINDOW: NINA_WINDOW" >&2; exit 1; }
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
"$WINDOW/packaging/install-window.sh" "$R"   # her window: /usr/bin/nina-ui, its desktop entry, autostart and icons
{ echo "nina-ui: Nina's core (/opt/nina: GPL-3.0, /opt/nina/LICENSE and THIRD-PARTY.md) and her window (/usr/bin/nina-ui,"
  echo "nina-xdg-integration $(git -C "$WINDOW" rev-parse --short HEAD 2>/dev/null || echo '?'), under its own licence, below)."
  echo; echo "Her window's licence:"; echo; cat "$R/usr/share/doc/nina-ui/window.LICENSE"; } > "$R/usr/share/doc/nina-ui/copyright"
install -m 755 "$HERE/postinst" "$HERE/prerm" "$HERE/postrm" "$R/DEBIAN/"
size=$(du -sk "$R" | cut -f1)
cat > "$R/DEBIAN/control" <<C
Package: nina-ui
Version: $VERSION
Architecture: $ARCH
Maintainer: nina-ai-dev <https://github.com/nina-ai-dev>
Section: misc
Priority: optional
Installed-Size: $size
Depends: ca-certificates, libstdc++6, tzdata, pulseaudio-utils, init-system-helpers (>= 1.50), $("$WINDOW/packaging/install-window.sh" --depends)
Recommends: mpd
Suggests: gnome-shell-extension-appindicator
Conflicts: nina-core
Replaces: nina-core
Provides: nina-core
Homepage: https://github.com/nina-ai-dev/nina-live
Description: Nina, a home and office companion
 Her voice, her rules and her panel, run in each account as a systemd user
 service, and her window: her panel in a window of its own, in the top
 bar's tray, or full screen on a kiosk. Her settings, keys, memory and
 plugins are the account's own (~/.config/nina, ~/.local/share/nina); the
 package never holds any. It takes the place of the nina-core package.
C
if grep -rIlE 'AIza[0-9A-Za-z_-]{30}|sk-or-v1-[0-9a-f]{20}|-----BEGIN [A-Z ]*PRIVATE KEY' "$R"; then echo "build.sh: a key is in the package" >&2; exit 1; fi
chmod -R u+rwX,go+rX,go-w "$R"
mkdir -p "$OUT"
dpkg-deb --root-owner-group -Zxz --build "$R" "$OUT/nina-ui_${VERSION}_${ARCH}.deb" >/dev/null
echo "$OUT/nina-ui_${VERSION}_${ARCH}.deb"
