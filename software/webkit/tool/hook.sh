# Playwright's WebKit with the libraries it needs beside it. Playwright starts pw_run.sh.
# shellcheck shell=bash
. /src/desktop.sh
desktop_libs
mkdir -p "$T/browsers"
cp -a "$DL"/unpack/. "$T/browsers/"
for script in "$T"/browsers/webkit-*/pw_run.sh; do
  sed -i "1a . $T/env.sh" "$script"
done
# The launchers of MiniBrowser replace LD_LIBRARY_PATH: keep the libraries of env.sh behind the bundle's own.
for script in "$T"/browsers/webkit-*/minibrowser-*/MiniBrowser; do
  sed -i 's|^\(export LD_LIBRARY_PATH="${MYDIR}/lib:${MYDIR}/sys/lib\)"$|\1:${LD_LIBRARY_PATH}"|' "$script"
  grep -q '${MYDIR}/sys/lib:${LD_LIBRARY_PATH}"' "$script" || { echo "$script sets LD_LIBRARY_PATH differently" >&2; exit 1; }
done
