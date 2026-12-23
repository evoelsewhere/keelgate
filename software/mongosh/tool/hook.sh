# MongoDB's own release build of its shell.
# shellcheck shell=bash
mkdir -p "$T/env/bin" "$T/env/lib"
cp "$DL"/unpack/mongosh-*/bin/mongosh "$T/env/bin/"
if compgen -G "$DL/unpack/mongosh-*/bin/*.so" > /dev/null; then cp "$DL"/unpack/mongosh-*/bin/*.so "$T/env/lib/"; fi
