# Playwright's WebKit with the libraries it needs beside it. Playwright starts pw_run.sh.
# shellcheck shell=bash
# shellcheck source=/dev/null
. /src/desktop.sh
desktop_libs
mkdir -p "$T/browsers"
cp -a "$DL"/unpack/. "$T/browsers/"
for script in "$T"/browsers/webkit-*/pw_run.sh; do
  sed -i "1a . $T/env.sh" "$script"
done
# The launchers of MiniBrowser replace LD_LIBRARY_PATH: keep the libraries of env.sh behind the bundle's own.
# shellcheck disable=SC2016 # the launcher expands these, not this script
for script in "$T"/browsers/webkit-*/minibrowser-*/MiniBrowser; do
  sed -i 's|^\(export LD_LIBRARY_PATH="${MYDIR}/lib:${MYDIR}/sys/lib\)"$|\1:${LD_LIBRARY_PATH}"|' "$script"
  grep -q '${MYDIR}/sys/lib:${LD_LIBRARY_PATH}"' "$script" || { echo "$script sets LD_LIBRARY_PATH differently" >&2; exit 1; }
done
# WPE draws through EGL even without a screen. Mesa renders in software, and libglvnd must be told where Mesa is.
[ -f "$DL/root/usr/share/glvnd/egl_vendor.d/50_mesa.json" ] || { echo "debs.txt brings no EGL driver" >&2; exit 1; }
cp -a "$DL/root/usr/share/glvnd" "$T/share/"
if [ -d "$DL/root/usr/share/drirc.d" ]; then cp -a "$DL/root/usr/share/drirc.d" "$T/share/"; fi
cat >> "$T/env.sh" <<SH
export __EGL_VENDOR_LIBRARY_DIRS=$T/share/glvnd/egl_vendor.d
export LIBGL_DRIVERS_PATH=$T/lib/dri
export GBM_BACKENDS_PATH=$T/lib/gbm
SH
