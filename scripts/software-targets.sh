#!/usr/bin/env bash
# Prints the bake targets of the tool images that changed since a commit, one a line, for CI. A change to what every
# tool is built with names all of them, as an unknown commit does (the group "software").
#
# Usage: scripts/software-targets.sh BASE

set -euo pipefail
CDPATH='' cd -- "$(dirname "$0")/.."

base=${1:?usage: scripts/software-targets.sh BASE}
if ! git rev-parse --quiet --verify "$base^{commit}" > /dev/null; then
  echo software
  exit 0
fi

changed=$(git diff --name-only --no-renames "$base" HEAD -- software backend/Dockerfile.software)
if grep -qxE 'backend/Dockerfile\.software|software/(build\.sh|desktop\.sh|fetch\.py)' <<< "$changed"; then
  echo software
  exit 0
fi

# A change in software/<name>/tool reaches every version of the tool.
while IFS=/ read -r top name version _; do
  [ "$top" = software ] && [ -n "$version" ] || continue
  [ "$version" != tool ] || version='*'
  # shellcheck disable=SC2086 # the version may be a pattern
  for folder in software/"$name"/$version; do
    if [ -d "$folder" ] && [ "${folder##*/}" != tool ]; then
      v=${folder##*/}
      echo "keelgate-software-$name-${v//./_}"
    fi
  done
done <<< "$changed" | sort -u
