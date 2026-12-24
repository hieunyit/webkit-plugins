#!/usr/bin/env bash
# usage: images/build.sh <base> ...   builds cronhub-lab-<name> images
set -euo pipefail
cd "$(dirname "$0")"
for base in "$@"; do
  name="cronhub-lab-${base//[:\/]/-}"
  docker build -q --build-arg BASE="$base" -t "$name" -f Dockerfile . >/dev/null
  echo "built $name"
done
