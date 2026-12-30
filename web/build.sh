#!/bin/sh
# Builds the converter of the web page (index.html). Run it after changes to the Go code, and commit
# the files it writes: GitHub Pages serves them as they are.
set -e
cd "$(dirname "$0")"
T=$(mktemp -d)
GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" -o "$T/c64snd.wasm" ../cmd/c64web
gzip -9nc "$T/c64snd.wasm" > c64snd.wasm.gz
R=$(go env GOROOT)
cp "$R/lib/wasm/wasm_exec.js" wasm_exec.js # must be from the same Go version
chmod 644 wasm_exec.js

# the licences of what is inside
{
  echo "The converter contains the following parts by others."
  printf '\n\n==== The Go standard library, and wasm_exec.js ====\n\n'
  for f in "$R/LICENSE" /usr/share/licenses/go/LICENSE; do
    if [ -f "$f" ]; then cat "$f"; break; fi
  done
  printf '\n\n==== Basic Pitch, the network that finds notes ====\n\n'
  cat ../notes/model/LICENSE
  GOOS=js GOARCH=wasm go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ../cmd/c64web | sort -u |
    while read -r name version dir; do
      printf '\n\n==== %s %s ====\n\n' "$name" "$version"
      n=0
      for f in "$dir"/LICEN* "$dir"/COPYING* "$dir"/UNLICENSE*; do
        if [ -f "$f" ]; then cat "$f"; n=1; fi
      done
      [ $n = 1 ] || { echo "$name has no licence file" >&2; exit 1; }
    done
} > licenses.txt
rm -r "$T"
ls -l c64snd.wasm.gz licenses.txt
