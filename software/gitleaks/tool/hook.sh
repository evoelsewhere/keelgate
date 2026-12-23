# The publisher's own release build.
# shellcheck shell=bash
mkdir -p "$T/env/bin"
find "$DL/unpack" -type f -name gitleaks -exec install -m 0755 {} "$T/env/bin/gitleaks" \;
