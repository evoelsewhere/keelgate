#!/usr/bin/env bash
# Lays one tool out under /opt/keelgate/software/<name>: the conda environment in env/, what tool/hook.sh adds, and
# exports/ with only the commands that tool/commands lists. backend/Dockerfile.software runs it.
set -euo pipefail

case "$TARGETARCH" in
  amd64) platform=linux-64 triplet=x86_64-linux-gnu uvplatform=x86_64-manylinux_2_39 ;;
  arm64) platform=linux-aarch64 triplet=aarch64-linux-gnu uvplatform=aarch64-manylinux_2_39 ;;
  *) echo "unsupported architecture: $TARGETARCH" >&2; exit 1 ;;
esac
T=/opt/keelgate/software/${NAME:?}
DL=/dl
export T DL NAME VERSION TARGETARCH triplet platform
mkdir -p "$T/exports"

if [ -f "/src/version/$platform.lock" ]; then
  # A foreign architecture cannot run its own Python, so only a native build compiles .pyc files.
  nopyc=""
  [ "$TARGETARCH" = "$BUILDARCH" ] || nopyc=--no-pyc
  CONDA_SUBDIR=$platform CONDA_OVERRIDE_GLIBC=2.41 micromamba create -y -p "$T/env" --platform "$platform" \
    $nopyc --file "/src/version/$platform.lock"
fi

if [ -f "/src/version/requirements-$platform.lock" ]; then
  site=$(echo "$T"/env/lib/python3.*/site-packages)
  python=${site%/site-packages}
  uv pip install --no-cache --require-hashes --only-binary :all: --python-version "${python##*/python}" \
    --python-platform "$uvplatform" --target "$site" -r "/src/version/requirements-$platform.lock"
  rm -rf "${site:?}/bin"
fi

if [ -f /src/tool/hook.sh ]; then
  # shellcheck source=/dev/null
  . /src/tool/hook.sh
fi

# A sandbox reaches the outside through the proxy, whose CA keelgate mounts over the system bundle. A tool with a
# bundle of its own reads the system's instead.
find "$T" -name cacert.pem -type f | while read -r bundle; do
  ln -sfn /etc/ssl/certs/ca-certificates.crt "$bundle"
done

# shellcheck disable=SC2013 # one word a command
for command in $(cat /src/tool/commands 2>/dev/null); do
  if [ -f "/src/tool/wrap/$command" ]; then
    install -m 0755 "/src/tool/wrap/$command" "$T/exports/$command"
  elif [ ! -e "$T/exports/$command" ]; then
    [ -e "$T/env/bin/$command" ] || { echo "$NAME $VERSION has no command $command" >&2; exit 1; }
    ln -s "../env/bin/$command" "$T/exports/$command"
  fi
done

if [ -d "$T/env" ]; then
  rm -rf "${T:?}"/env/pkgs "${T:?}"/env/man "${T:?}"/env/share/{doc,man,info,gtk-doc}
  [ -f /src/tool/keep-static ] || find "$T/env" -name '*.a' -type f -delete
fi
chmod -R a+rX,go-w "$T"
