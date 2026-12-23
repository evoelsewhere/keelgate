#!/usr/bin/env bash
# Make the Compose bundle of the release: default it to the release tag, resolve every published image to a
# digest, write them next to the bundle as images.lock.env, and package deploy/compose as
# dist/keelgate-compose-<version>.tgz. Writes images.txt: every image docker-bake.hcl publishes, so a
# new bake target is listed and signed without touching this script. Fails on any empty digest.
#
# Env: TAG, VERSION, REGISTRY, IMAGE_NAMESPACE.
set -euo pipefail

: "${TAG:?}" "${VERSION:?}" "${REGISTRY:?}" "${IMAGE_NAMESPACE:?}"

digest_of() {
  local digest
  digest=$(docker buildx imagetools inspect "$1" --format '{{println .Manifest.Digest}}' | head -1)
  [ -n "${digest}" ] || { echo "::error::no digest resolved for $1" >&2; exit 1; }
  echo "${digest}"
}

work=$(mktemp -d)
cp -r deploy/compose "${work}/keelgate-compose-${VERSION}"
# The bundle runs its own release unless .env names another tag.
sed -i 's|${KEELGATE_TAG:-latest}|${KEELGATE_TAG:-'"${TAG}"'}|g' "${work}/keelgate-compose-${VERSION}/compose.yaml"
if grep -q 'KEELGATE_TAG:-latest' "${work}/keelgate-compose-${VERSION}/compose.yaml"; then
  echo "::error::compose.yaml still defaults to the latest tag" >&2; exit 1
fi
: > images.txt
lock="${work}/keelgate-compose-${VERSION}/images.lock.env"
{ echo "KEELGATE_VERSION=${VERSION}"; echo "KEELGATE_TAG=${TAG}"; } > "${lock}"

published=$(IMAGE_TAG="${TAG}" docker buildx bake --print -f docker-bake.hcl default software \
  | jq -r '.target[].tags[]' | sort -u)
for ref in ${published}; do
  digest=$(digest_of "${ref}")
  name=$(basename "${ref%:*}")
  echo "${ref%:*}@${digest}" >> images.txt
  echo "IMAGE_$(echo "${name}" | tr 'a-z-' 'A-Z_')=${ref%:*}@${digest}" >> "${lock}"
done

sort -u images.txt -o images.txt
[ -s images.txt ] || { echo "::error::no images resolved from docker-bake.hcl" >&2; exit 1; }

mkdir -p dist
tar -C "${work}" -czf "dist/keelgate-compose-${VERSION}.tgz" "keelgate-compose-${VERSION}"
