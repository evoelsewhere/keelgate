#!/usr/bin/env bash
# Signs every image in images.txt that the release publishes under its own namespace.
# Env: REGISTRY, IMAGE_NAMESPACE.
# Signing is keyless: cosign uses the job's GitHub OIDC token as the identity.
set -euo pipefail
: "${REGISTRY:?}" "${IMAGE_NAMESPACE:?}"
# shellcheck source=.github/scripts/cosign-retry.sh
source "$(dirname "$0")/cosign-retry.sh"
signing_config="$(cosign_signing_config)"

# images.txt also lists third-party images the bundle pins, such as OPA. The
# release can sign only the images it publishes under its own namespace.
grep "^${REGISTRY}/${IMAGE_NAMESPACE}/" images.txt | while read -r ref; do
  cosign_retry sign --yes --signing-config "${signing_config}" "${ref}"
done
