#!/bin/sh
# Writes the credentials the control-plane components present to the identity service
# (docs/adr/2026-12-15-docker-runtime.md, Decision 3), and the verifier file identity reads.
#
#   <dir>/components/<component>   one random secret per component, mounted into that component as a Compose secret
#   <dir>/component-credentials.json  {"components": {"<component>": "<hex sha256 of its secret>"}}, mounted into identity
#
# The component `config` (keelgate apply) keeps its own file, <dir>/config.credential, which this script
# creates when missing and records in the verifier. Existing secrets are never replaced, so rotating one
# is deleting its file and running this again, then recreating the services (`docker compose up -d`).
# The verifier is rewritten on every run, so a new component appears after one run.
#
# Usage: gen-component-credentials.sh [dir]     (default: secrets)
set -eu

dir=${1:-secrets}
components="egress-gateway keelgate-agents keelgate-triggers keelgate-events inference-gateway tool-gateway skills-service"

mkdir -p "$dir/components"
chmod 700 "$dir"

# A secret file is readable by the service that mounts it, which runs as another user than its owner, so the
# files are world-readable and the secrets directory (mode 700) is what keeps other users on the host out.
new_secret() {
  [ -s "$1" ] && return 0
  (umask 022 && openssl rand -hex 32 > "$1")
}

for c in $components; do
  new_secret "$dir/components/$c"
done
new_secret "$dir/config.credential"

digest() { tr -d '[:space:]' < "$1" | openssl dgst -sha256 -r | cut -d' ' -f1; }

tmp=$(mktemp "$dir/.component-credentials.XXXXXX")
{
  printf '{"components": {'
  for c in $components; do
    printf '"%s": "%s", ' "$c" "$(digest "$dir/components/$c")"
  done
  printf '"config": "%s"}}\n' "$(digest "$dir/config.credential")"
} > "$tmp"
chmod 644 "$tmp"
mv "$tmp" "$dir/component-credentials.json"
