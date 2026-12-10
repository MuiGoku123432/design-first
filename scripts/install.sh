#!/bin/sh
# Run from a Design First checkout. The temporary output and destination share
# a filesystem so updating an installed executable takes a single rename.
set -eu
repo=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
dest=${DESIGN_FIRST_BIN_DIR:-"$HOME/.local/bin"}
mkdir -p -- "$dest"
dest=$(CDPATH= cd -- "$dest" && pwd)
if [ -d "$dest/design-first" ]; then
  echo "Installation target is a directory: $dest/design-first" >&2
  exit 1
fi
stage=$(mktemp -d "$dest/.design-first-install.XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT
trap 'exit 1' HUP INT TERM
go build -C "$repo" -mod=readonly -buildvcs=true -o "$stage/design-first" ./cmd/df
"$stage/design-first" version
mv -f -- "$stage/design-first" "$dest/design-first"
printf 'Installed %s\n' "$dest/design-first"
