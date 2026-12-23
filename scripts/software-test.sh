#!/usr/bin/env bash
# Tries the tool images of the software catalogue as a sandbox runs them: in the sandbox base image with no network,
# no capabilities, a read-only root, a user other than root, and each tool mounted read-only at
# /opt/keelgate/software/<name>. Each test builds or converts something, not only --version.
#
# Usage: scripts/software-test.sh [NAME[/VERSION]...]   (none means every tool)
#
# Build the images first:  make software-images
# SOFTWARE_PREFIX, SOFTWARE_TAG   the images are <prefix>software-<name>-<version>:<tag>
# SANDBOX_IMAGE                   the sandbox base image to run in
# Some tests first fetch a project's dependencies with the network on, as a setup step would: Playwright's library,
# Maven's plugins and the PostgreSQL and Redis service images.

set -euo pipefail
CDPATH='' cd -- "$(dirname "$0")/.."

PREFIX=${SOFTWARE_PREFIX:-ghcr.io/keelgate/keelgate-}
TAG=${SOFTWARE_TAG:-latest}
BASE=${SANDBOX_IMAGE:-ghcr.io/keelgate/keelgate-sandbox-base:latest}
CATALOGUE=backend/internal/platform/software
LABEL=io.keelgate.software-test=1
RUN_ID=swtest$$

cleanup() {
  docker ps -aq --filter "label=$LABEL" --filter "name=$RUN_ID" | xargs -r docker rm -f > /dev/null 2>&1 || true
  docker volume ls -q --filter "name=$RUN_ID" | xargs -r docker volume rm > /dev/null 2>&1 || true
}
trap cleanup EXIT

# entry NAME FIELD prints default, versions, uses or variables of a tool of tools.yaml.
entry() {
  python3 - "$CATALOGUE/tools.yaml" "$1" "$2" <<'PY'
import json, re, sys
path, name, field = sys.argv[1:]
block = next(b for b in re.split(r"(?m)^- name: ", open(path).read())[1:] if b.split("\n", 1)[0] == name)
if field == "default":
    print(re.search(r'(?m)^  default: "(.+)"', block)[1])
elif field == "versions":
    print(*re.findall(r'\{version: "([^"]+)"', block))
elif field == "uses":
    m = re.search(r"(?m)^  uses: \[(.*)\]", block)
    print(*(m[1].split(", ") if m else []))
else:
    m = re.search(r"(?m)^  variables: \{(.*)\}", block)
    for key, value in re.findall(r'(\w+): ("(?:[^"\\]|\\.)*")', m[1] if m else ""):
        print(f"{key}={json.loads(value)}")
PY
}

# volume NAME VERSION fills a volume from the tool's image, as the driver does, and prints its name.
volume() {
  local volume=$RUN_ID-$1-$2
  if ! docker volume inspect "$volume" > /dev/null 2>&1; then
    docker volume create --label "$LABEL" "$volume" > /dev/null
    docker run --rm --label "$LABEL" --network none -v "$volume:/out" "${PREFIX}software-$1-$2:$TAG" \
      sh -c 'cp -a /software/. /out/ && : > /out/.complete'
  fi
  echo "$volume"
}

# The home folder of the tests, which keeps what a setup step fetched.
home_volume() {
  local volume=$RUN_ID-home
  if ! docker volume inspect "$volume" > /dev/null 2>&1; then
    docker volume create --label "$LABEL" "$volume" > /dev/null
    docker run --rm --label "$LABEL" --user 0 -v "$volume:/home/t" "$BASE" \
      sh -c 'touch /home/t/.keep && chown -R 100:100 /home/t' # an empty volume would lose its owner again
  fi
  echo "$volume"
}

# mounts TOOL[/VERSION]... sets ARGS to the mounts, the PATH and the variables of those tools and what they use.
mounts() {
  ARGS=()
  local path="" spec name version use queue=("$@") seen=" "
  while [ ${#queue[@]} -gt 0 ]; do
    spec=${queue[0]}
    queue=("${queue[@]:1}")
    name=${spec%%/*}
    case "$seen" in *" $name "*) continue ;; esac
    seen="$seen$name "
    version=${spec#"$name"}
    version=${version#/}
    [ -n "$version" ] || version=$(entry "$name" default)
    ARGS+=(-v "$(volume "$name" "$version"):/opt/keelgate/software/$name:ro")
    while IFS= read -r use; do
      if [ -n "$use" ]; then ARGS+=(-e "$use"); fi
    done < <(entry "$name" variables)
    for use in $(entry "$name" uses); do queue+=("$use"); done
    path=$path/opt/keelgate/software/$name/exports:
  done
  ARGS+=(-e "SOFTWARE_PATH=$path")
}

# sandbox [docker run options] reads a script from stdin and runs it with the mounts of the last mounts call.
sandbox() {
  local network=(--network none) # a test that reaches a service names that service's network itself
  case " $* " in *" --network "*) network=() ;; esac
  docker run --rm -i --label "$LABEL" "${network[@]}" --cap-drop ALL --security-opt no-new-privileges --read-only \
    --user 100:100 --tmpfs /tmp:exec,mode=1777 -v "$(home_volume):/home/t" -e HOME=/home/t -w /home/t "${ARGS[@]}" "$@" "$BASE" \
    bash -c 'export PATH="$SOFTWARE_PATH$PATH"; rm -rf "$HOME/w"; mkdir -p "$HOME/w"; cd "$HOME/w"; exec bash -euo pipefail -s'
}

# setup reads a script and runs it with the network on and a writable home, before the test itself.
setup() {
  docker run --rm -i --label "$LABEL" --user 100:100 -v "$(home_volume):/home/t" -e HOME=/home/t -w /home/t \
    "${ARGS[@]}" "$@" "$BASE" bash -c 'export PATH="$SOFTWARE_PATH$PATH"; exec bash -euo pipefail -s'
}

# service NAME starts the service image of services.yaml with no network, which a test joins.
service() {
  local image digest
  read -r image digest < <(python3 - "$CATALOGUE/services.yaml" "$1" <<'PY'
import re, sys
block = next(b for b in re.split(r"(?m)^- name: ", open(sys.argv[1]).read())[1:] if b.split("\n", 1)[0] == sys.argv[2])
print(*re.search(r'tag: "([^"]+)", digest: "([^"]+)"', block).groups())
PY
  )
  shift
  docker run -d --label "$LABEL" --name "$RUN_ID-$1" --network none "${@:2}" "${image%:*}@$digest" > /dev/null
}

. scripts/software-tests.sh

wanted=("$@")
if [ ${#wanted[@]} -eq 0 ]; then
  mapfile -t wanted < <(sed -n 's/^- name: //p' "$CATALOGUE/tools.yaml")
fi
failed=()
for spec in "${wanted[@]}"; do
  name=${spec%%/*}
  versions=${spec#"$name"}
  versions=${versions#/}
  [ -n "$versions" ] || versions=$(entry "$name" versions)
  for version in $versions; do
    echo "=== $name $version"
    start=$SECONDS
    if (set -e; "test_${name//-/_}" "$version"); then
      echo "--- PASS $name $version ($((SECONDS - start))s)"
    else
      echo "--- FAIL $name $version"
      failed+=("$name/$version")
    fi
    cleanup
  done
done
if [ ${#failed[@]} -gt 0 ]; then
  echo "failed: ${failed[*]}" >&2
  exit 1
fi
