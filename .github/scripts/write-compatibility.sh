#!/usr/bin/env bash
# Writes compatibility.yaml: the container engines and database versions a release is tested on.
# Keep the engine list in step with the engine matrix in backend-ci.yml. Env: TAG.
set -euo pipefail
: "${TAG:?}"
cat > compatibility.yaml <<YAML
release: ${TAG}
engines:
  docker-engine: ["27", "28"]
  docker-desktop: ["wsl2"]
  podman: ["5.x rootless"]
  compose: ["2.30+"]
postgresql:
  supported: ["16", "17", "18"]
YAML
