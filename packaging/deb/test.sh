#!/usr/bin/env bash
# packaging/deb/test.sh IMAGE DEB DEB2 [OLDCORE OLDUI]: nina-ui in a clean container of IMAGE (ubuntu:22.04, ubuntu:24.04,
# debian:12…): installed (her core and her window), her first start in a new account with no key (her settings, her
# panel's token and address written; her panel answers only with the token), an upgrade to DEB2 (the account's files
# byte for byte the same), removed and purged (the account's files stay). CONTROL: no key in /opt/nina.
# With OLDCORE and OLDUI (the last nina-core package and the last window-only nina-ui, 0.1.5; OLDUI "-": nina-core
# alone, as on a Raspberry Pi), the way from them, in a second clean container: both installed, her first start in an
# account, then DEB installed: nina-core goes, nina-ui is DEB's, her services are on, she starts again on the
# account's files, which are byte for byte the same.
# Needs Docker and the network (apt, her marketplace).
set -euo pipefail
IMAGE=${1:?IMAGE}; DEB=$(realpath "${2:?DEB}"); DEB2=$(realpath "${3:?DEB2 (a later version)}")
OLDCORE=${4:-}; OLDUI=${5:-}
HERE=$(cd "$(dirname "$0")" && pwd)
docker run --rm -i -v "$DEB:/tmp/a.deb:ro" -v "$DEB2:/tmp/b.deb:ro" "$IMAGE" bash -s <<'IN'
set -euo pipefail
fail() { echo "FAIL: $*"; exit 1; }
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq >/dev/null
apt-get install -y -qq curl /tmp/a.deb >/dev/null 2>&1 || { apt-get install -y /tmp/a.deb | tail -5; fail "install"; }
. /etc/os-release; echo "== $PRETTY_NAME: installed $(dpkg-query -W -f '${Version}' nina-ui)"
for f in /opt/nina/bin/nina /opt/nina/bin/nina-start /opt/nina/bin/nina-plugin /opt/nina/bin/nina-radard /opt/nina/bin/nina-radard-start \
         /usr/lib/systemd/user/nina.service /usr/lib/systemd/user/nina-radard.service \
         /opt/nina/etc/desktop/nina.yaml /opt/nina/etc/desktop/dialogue.yaml /opt/nina/lib/libmetis_rt.so.0 \
         /opt/nina/plugins/personality/plugin.yaml /opt/nina/plugins/personality/domains/image.golden \
         /opt/nina/plugins/nina-google-plugin/plugin.yaml /opt/nina/plugins/nina-google-plugin/bin/nina-google.wasm; do [ -e "$f" ] || fail "no $f"; done
[ "$(readlink /usr/bin/nina)" = /opt/nina/bin/nina ] || fail "/usr/bin/nina"
[ -L /etc/systemd/user/default.target.wants/nina.service ] || fail "her user service not on for every account"
[ -L /etc/systemd/user/default.target.wants/nina-radard.service ] || fail "her radar's user service not on for every account"
grep -q "^ConditionPathExists=%h/.config/nina/radar.env" /usr/lib/systemd/user/nina-radard.service || fail "her radar runs without its settings"
/opt/nina/bin/nina-radard -h 2>&1 | grep -q -- -nina-token || fail "nina-radard has no -nina-token"
ldd /opt/nina/bin/nina | grep -q "not found" && { ldd /opt/nina/bin/nina | grep "not found"; fail "a library missing"; }
echo "ok files, links, unit on, libraries found"
for f in /usr/bin/nina-ui /usr/share/applications/live.nina.ui.desktop /etc/xdg/autostart/live.nina.ui.desktop \
         /usr/share/icons/hicolor/48x48/apps/live.nina.ui.png /usr/share/doc/nina-ui/copyright; do
  [ -e "$f" ] || fail "her window: no $f"; done
grep -q "Her window's licence" /usr/share/doc/nina-ui/copyright || fail "the copyright file has no licence for her window"
python3 -c 'import gi; gi.require_version("Gtk", "3.0"); gi.require_version("WebKit2", "4.1"); gi.require_version("AyatanaAppIndicator3", "0.1"); from gi.repository import WebKit2, AyatanaAppIndicator3' \
  || fail "her window's libraries (GTK 3, WebKitGTK 4.1, the tray's indicator)"
echo "ok her window: nina-ui, its menu entry, autostart and icons; GTK, WebKitGTK and the indicator load"
! grep -rIlE 'AIza[0-9A-Za-z_-]{30}|sk-or-v1-[0-9a-f]{20}|-----BEGIN [A-Z ]*PRIVATE KEY' /opt/nina || fail "a key in /opt/nina"
echo "ok CONTROL: no key in the package"
useradd -m -u 1001 ada
su ada -c 'timeout 60 /opt/nina/bin/nina-start > /tmp/nina.log 2>&1 &'
for i in $(seq 1 60); do [ -s /home/ada/.config/nina/panel.url ] && curl -s -o /dev/null "$(cat /home/ada/.config/nina/panel.url)/" && break; sleep 1; done
C=/home/ada/.config/nina; url=$(cat $C/panel.url); tok=$(cat $C/panel.token)
[ "$url" = http://127.0.0.1:8771 ] || fail "her panel's address for uid 1001: $url"
[ ${#tok} = 64 ] || fail "her panel's token: ${#tok} characters"
[ "$(stat -c %a $C)" = 700 ] && [ "$(stat -c %a $C/panel.token)" = 600 ] && [ "$(stat -c %a $C/keys)" = 700 ] || fail "modes: $(stat -c '%n %a' $C $C/panel.token $C/keys)"
grep -q "addr: \"127.0.0.1:8771\", token_file: $C/panel.token" $C/dialogue.yaml || fail "her settings: $(grep web: $C/dialogue.yaml)"
echo "ok first start: settings, token (64 hex, 600), address $url"
# a port of the person's own (panel.port): at the first start, and changed later
useradd -m -u 1002 bob
install -d -o bob -m 700 /home/bob/.config /home/bob/.config/nina
echo 8790 > /home/bob/.config/nina/panel.port; chown bob /home/bob/.config/nina/panel.port
su bob -c 'timeout 20 /opt/nina/bin/nina-start > /tmp/bob.log 2>&1 &'
for i in $(seq 1 20); do [ -s /home/bob/.config/nina/panel.url ] && break; sleep 1; done
[ "$(cat /home/bob/.config/nina/panel.url)" = http://127.0.0.1:8790 ] || fail "panel.port 8790 at the first start: $(cat /home/bob/.config/nina/panel.url)"
grep -q 'addr: "127.0.0.1:8790"' /home/bob/.config/nina/dialogue.yaml || fail "panel.port in her settings: $(grep web: /home/bob/.config/nina/dialogue.yaml)"
for i in $(seq 1 25); do curl -s -o /dev/null http://127.0.0.1:8790/ && break; sleep 1; done
[ "$(curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:8790/api/state)" = 401 ] || fail "her panel on 8790"
pkill -u bob -f /opt/nina/bin/nina || true; sleep 2
echo 8791 > /home/bob/.config/nina/panel.port
su bob -c 'timeout 5 /opt/nina/bin/nina-start > /tmp/bob2.log 2>&1' || true
[ "$(cat /home/bob/.config/nina/panel.url)" = http://127.0.0.1:8791 ] && grep -q 'addr: "127.0.0.1:8791"' /home/bob/.config/nina/dialogue.yaml || fail "panel.port changed to 8791: $(cat /home/bob/.config/nina/panel.url)"
pkill -u bob -f /opt/nina/bin/nina || true
echo "ok panel.port: 8790 at the first start (her panel answers there), 8791 when changed"
code() { curl -s -o /dev/null -w '%{http_code}' "$@"; }
[ "$(code $url/api/state)" = 401 ] || fail "her panel without the token: $(code $url/api/state)"
[ "$(code -H "Authorization: Bearer $tok" $url/api/state)" = 200 ] || { tail -20 /tmp/nina.log; fail "her panel with the token"; }
loc=$(curl -s -o /dev/null -w '%{redirect_url}' "$url/?token=$tok")
echo "ok her panel: 401 without the token, 200 with it; a page with it goes on to $loc"
for p in search google-services; do
  [ -d /home/ada/.local/share/nina/plugins/cache/nina-plugins/$p ] && echo "ok her $p plugin installed at her first start" || echo "note: $p plugin not installed (network?)"
done
# Nina's own sign-in client, where the package has it: the account's copy, 600 (her setup's guide: a Google sign-in)
if [ -s /opt/nina/etc/nina-signin-desktop.json ]; then
  cmp -s /opt/nina/etc/nina-signin-desktop.json $C/nina-signin-desktop.json && [ "$(stat -c %a $C/nina-signin-desktop.json)" = 600 ] || fail "the account's copy of Nina's sign-in client"
  echo "ok Nina's sign-in client: the account's copy, 600"
else
  echo "note: a package without Nina's sign-in client (no CI secret)"
fi
# her radio (Recommends: mpd): MPD came with her; her first start wrote the account's own on a port of its own (uid
# 1001: 6602; the machine's MPD keeps 6600), and her settings name it; it starts with those settings and answers
dpkg -s mpd >/dev/null 2>&1 || fail "MPD did not come with her (Recommends)"
MC=/home/ada/.config/mpd/mpd.conf
grep -q '^port            "6602"' $MC || fail "the account's MPD: $(grep port $MC 2>&1)"
grep -q 'mpd: "127.0.0.1:6602"' $C/nina.yaml || fail "her settings name no player: $(grep 'mpd:' $C/nina.yaml)"
su ada -c "mpd $MC" >/dev/null 2>&1 || fail "the account's MPD does not start with its settings"
greet=$(timeout 5 bash -c 'exec 3<>/dev/tcp/127.0.0.1/6602; head -1 <&3') || true
case "$greet" in "OK MPD"*) ;; *) fail "the account's MPD does not answer on 6602: $greet" ;; esac
echo "ok her radio: MPD installed with her, the account's own on 6602, named in her settings, answering"
pkill -u ada -x mpd || true
pkill -u ada -f nina || true; sleep 2
sum() { find /home/ada/.config/nina /home/ada/.local/share/nina -type f ! -name 'nina.db*' ! -name charter.md -exec sha256sum {} + | sort; }
echo "a-key-that-is-not-real" > $C/keys/gemini.key; chown ada $C/keys/gemini.key; chmod 600 $C/keys/gemini.key
echo "# the person's own change" >> $C/nina.yaml
before=$(sum)
apt-get install -y -qq /tmp/b.deb >/dev/null 2>&1 || fail "upgrade"
[ "$(sum)" = "$before" ] || fail "an upgrade changed the account's files"
echo "ok upgrade to $(dpkg-query -W -f '${Version}' nina-ui): the account's settings, keys and token unchanged"
apt-get remove -y -qq nina-ui >/dev/null 2>&1 || fail "remove"
[ ! -e /opt/nina/bin/nina ] && [ ! -L /etc/systemd/user/default.target.wants/nina.service ] || fail "removed: files or the unit's link left"
[ "$(sum)" = "$before" ] || fail "removal touched the account's files"
[ ! -e /usr/bin/nina-ui ] || fail "removed: her window left"
apt-get purge -y -qq nina-ui >/dev/null 2>&1; [ "$(sum)" = "$before" ] || fail "purge touched the account's files"
echo "ok removed and purged: the account's files stay"
echo "PASS $PRETTY_NAME"
IN
[ -n "$OLDCORE" ] || exit 0
OLDCORE=$(realpath "$OLDCORE"); ui=()   # OLDUI "" or "-": nina-core alone (a Raspberry Pi's way, the window never there)
case "$OLDUI" in ""|-) ;; *) ui=(-v "$(realpath "$OLDUI"):/tmp/ui.deb:ro") ;; esac
docker run --rm -i -v "$DEB:/tmp/a.deb:ro" -v "$OLDCORE:/tmp/core.deb:ro" "${ui[@]}" "$IMAGE" bash -s <<'IN'
set -euo pipefail
fail() { echo "FAIL: $*"; exit 1; }
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq >/dev/null
old=/tmp/core.deb; [ -e /tmp/ui.deb ] && old="$old /tmp/ui.deb"
apt-get install -y -qq curl $old >/dev/null 2>&1 || fail "the old packages' install"
. /etc/os-release; echo "== $PRETTY_NAME, from nina-core $(dpkg-query -W -f '${Version}' nina-core) and nina-ui $(dpkg-query -W -f '${Version}' nina-ui 2>/dev/null || echo none)"
useradd -m -u 1001 ada
su ada -c 'timeout 40 /opt/nina/bin/nina-start > /tmp/nina.log 2>&1 &'
for i in $(seq 1 40); do [ -s /home/ada/.config/nina/panel.url ] && curl -s -o /dev/null "$(cat /home/ada/.config/nina/panel.url)/" && break; sleep 1; done
C=/home/ada/.config/nina; [ -s $C/panel.token ] || { tail -20 /tmp/nina.log; fail "her first start under nina-core"; }
pkill -u ada -f nina || true; sleep 2
echo "a-key-that-is-not-real" > $C/keys/gemini.key; chown ada $C/keys/gemini.key; chmod 600 $C/keys/gemini.key
sum() { find /home/ada/.config/nina /home/ada/.local/share/nina -type f ! -name 'nina.db*' ! -name charter.md -exec sha256sum {} + | sort; }
before=$(sum)
apt-get install -y -qq /tmp/a.deb >/dev/null 2>&1 || { apt-get install -y /tmp/a.deb | tail -8; fail "nina-ui over nina-core"; }
[ "$(dpkg-query -W -f '${db:Status-Status}' nina-core 2>/dev/null)" != installed ] || fail "nina-core still installed"   # removed (config-files: dpkg's record until a purge)
echo "ok nina-ui $(dpkg-query -W -f '${Version}' nina-ui) installed; nina-core gone"
for f in /opt/nina/bin/nina /usr/bin/nina-ui /usr/lib/systemd/user/nina.service; do [ -e "$f" ] || fail "no $f"; done
[ -L /etc/systemd/user/default.target.wants/nina.service ] || fail "her user service is off after the way from nina-core"
[ -L /etc/systemd/user/default.target.wants/nina-radard.service ] || fail "her radar's user service is off after the way from nina-core"
[ "$(sum)" = "$before" ] || fail "the way from nina-core changed the account's files"
echo "ok her services on, the account's files byte for byte the same"
su ada -c 'timeout 40 /opt/nina/bin/nina-start > /tmp/nina2.log 2>&1 &'
url=$(cat $C/panel.url); tok=$(cat $C/panel.token)
for i in $(seq 1 40); do curl -s -o /dev/null "$url/" && break; sleep 1; done
[ "$(curl -s -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $tok" $url/api/state)" = 200 ] || { tail -20 /tmp/nina2.log; fail "she does not start again on the account's files"; }
echo "ok she starts again under nina-ui, with the account's token"
pkill -u ada -f nina || true
echo "PASS from nina-core $PRETTY_NAME"
IN
