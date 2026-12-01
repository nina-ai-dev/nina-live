#!/bin/sh
# Nina in a container. /data must be writable by user 10001.
set -eu
umask 077
mkdir -p /data/keys /data/plugins
[ -e /data/dialogue.yaml ] || cp /opt/nina/etc/dialogue.yaml /data/dialogue.yaml
cat /opt/nina/prompts/nina.md /opt/nina/prompts/voice.md > /data/charter.md
exec /opt/nina/bin/nina -config "${NINA_CONFIG:-/opt/nina/etc/nina.yaml}" "$@"
