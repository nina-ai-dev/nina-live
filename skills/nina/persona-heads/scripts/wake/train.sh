#!/usr/bin/env bash
# train.sh: a persona's wake word on Pascal (clips, augment, train), as Nina's own (fsttm-live scripts/wakeword,
# nina.yml as the model config). Models: $OWW_DIR/<name>/<name>.onnx.
#   OWW_DIR=~/work/oww train.sh name...      (lower-case names; the spoken form is capitalised)
set -u
[ $# -gt 0 ] || { echo "usage: train.sh name..." >&2; exit 2; }
OWW=${OWW_DIR:-$HOME/work/oww}; cd "$OWW"
PY=$OWW/.venv/bin/python
W=$(cd "$(dirname "$0")" && pwd)
for name in "$@"; do
  Name=$(echo ${name:0:1} | tr a-z A-Z)${name:1}
  echo "== $name: clips $(date +%T)"
  sed -e "s/^model_name: nina/model_name: $name/" -e "s/^target_phrase: \[\"nina\"\]/target_phrase: [\"$name\"]/" \
      -e "s|^output_dir: ./nina|output_dir: ./$name|" nina.yml > $name.yml
  $PY $W/gen_name.py $Name ./$name/$name > $name.gen.log 2>&1 || { echo "== $name: clips FAILED"; continue; }
  echo "== $name: augment $(date +%T)"
  $PY openWakeWord/openwakeword/train.py --training_config $name.yml --augment_clips > $name.aug.log 2>&1 || { echo "== $name: augment FAILED"; continue; }
  echo "== $name: train $(date +%T)"
  $PY openWakeWord/openwakeword/train.py --training_config $name.yml --train_model > $name.train.log 2>&1
  [ -f $name/$name.onnx ] && echo "== $name: model $(stat -c %s $name/$name.onnx) bytes $(date +%T)" || echo "== $name: train FAILED (see $name.train.log)"
done
