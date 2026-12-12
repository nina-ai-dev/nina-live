#!/usr/bin/env bash
# Reruns the memory-search design checks on synthetic data only (nothing here is Nina's runtime, and nothing is
# downloaded: GOPROXY=off, so modernc.org/sqlite v1.63.0 must already be in the module cache).
#   NINA=… METISC=… check/rag/run.sh > check/rag/results.txt      (the timings change from run to run)
set -eu
here=$(cd "$(dirname "$0")" && pwd)
NINA=${NINA:-$HOME/repo/pascal-main/nina-live}
METISC=${METISC:-$HOME/repo/pascal-main/perotheia-packages/metis-lang/src/metisc}
export GOWORK=off GOFLAGS=-mod=mod GOPROXY=off
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
for c in vec recall; do
  mkdir -p "$tmp/$c" && cd "$tmp/$c"
  printf 'module %scheck\ngo 1.26.0\nrequire modernc.org/sqlite v1.63.0\n' $c > go.mod
  cp "$NINA/go.sum" . && cp "$here/$c.go.txt" main.go
done
cd "$tmp/recall" && mkdir nlog && cp "$NINA/log/log.go" nlog/
{ echo 'package main'; echo 'import ("strings"; "unicode")'
  awk '/^var stop = map/{p=1} p{print} /^}$/ && p && f{exit} /^func ftsQuery/{f=1}' "$NINA/core/memory.go"; } > query.go
echo "== recall: Nina's own log.Recall and ftsQuery, and variants without embeddings"; go run .
cd "$tmp/vec"; echo "== sqlite-vec in Nina's SQLite driver, beside FTS5 ($(uname -m), $(nproc) cores)"; go run .
for t in linux/arm64 android/arm64; do
  if GOOS=${t%/*} GOARCH=${t#*/} CGO_ENABLED=0 go build -o /dev/null .; then echo "builds for $t without cgo"; else echo "does not build for $t"; fi
done
cd "$here/../../llp"; echo "== relevance.llp (leaving, at home)"; "$METISC" --diagnostics relevance.llp; "$METISC" --run relevance.llp | grep '^Q'
sed 's/#init hearing(household) 1/#init hearing(group_chat) 1/' relevance.llp > "$tmp/relevance.llp"
echo "== the same, asked in a group chat"; "$METISC" --run "$tmp/relevance.llp" | grep '^Q'
