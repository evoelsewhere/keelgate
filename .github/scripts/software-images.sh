#!/usr/bin/env bash
# The tool images of the software catalogue on a push or a pull request. Beside the tag of its commit an image has a
# tag that names what it is built from, inputs-<hash>. A commit that changes nothing of a tool finds its image under
# that tag and gives it the commit's tag without a build, so every commit has the images of all tools.
#
# Usage: software-images.sh missing          the bake targets with no image for their inputs, one a line
#        software-images.sh tag TAG TARGETS  gives every tool image TAG. TARGETS, a JSON array, names the bake targets
#                                            this run built, which have TAG already and get their inputs tag
#
# Env: IMAGE_NAMESPACE, and a login that may read the registry, for tag also write to it.
set -euo pipefail
CDPATH='' cd -- "$(dirname "$0")/../.."

# One line a tool: its bake target, its image and its inputs tag. The paths are what backend/Dockerfile.software copies.
tools() {
  local target name version image hash
  docker buildx bake --print -f docker-bake.hcl software 2> /dev/null \
    | jq -r '.target | to_entries[] | [.key, .value.args.NAME, .value.args.VERSION, .value.tags[0]] | @tsv' \
    | while IFS=$'\t' read -r target name version image; do
      hash=$(git ls-tree HEAD -- backend/Dockerfile.software software/build.sh software/desktop.sh software/fetch.py \
        "software/${name}/tool" "software/${name}/${version}" | sha256sum | cut -c1-16)
      echo "${target} ${image%:*} inputs-${hash}"
    done
}

case "${1:-}" in
  missing)
    # An image that cannot be read counts as missing: a build too many does no harm.
    # shellcheck disable=SC2016 # the inner shell expands these
    tools | xargs -P 8 -L 1 bash -c 'docker buildx imagetools inspect "$1:$2" > /dev/null 2>&1 || echo "$0"' | sort
    ;;
  tag)
    export TAG=${2:?} TARGETS=${3:?}
    # shellcheck disable=SC2016 # the inner shell expands these
    tools | xargs -P 8 -L 1 bash -c '
      case "$TARGETS" in
        *"\"$0\""*) new=$2 from=$TAG ;;
        *) new=$TAG from=$2 ;;
      esac
      docker buildx imagetools create -t "$1:$new" "$1:$from" 2> /dev/null || { echo "::error::cannot tag $1:$from as $new"; exit 1; }'
    ;;
  *)
    echo "usage: software-images.sh missing | tag TAG TARGETS" >&2
    exit 2
    ;;
esac
