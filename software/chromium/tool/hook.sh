# Debian's Chromium, which may be redistributed, laid out under the names a project's Playwright looks for.
# shellcheck shell=bash
# shellcheck source=/dev/null
. /src/desktop.sh
desktop_libs
cp -a "$DL/root/usr/lib/chromium" "$T/chromium"
rm -f "${T:?}/chromium/chrome-sandbox"

case "$TARGETARCH" in amd64) arch=linux64 ;; arm64) arch=linux-arm64 ;; esac

launcher() {
  mkdir -p "$(dirname "$1")"
  printf '#!/bin/sh\n. %s/env.sh\nexec %s --no-sandbox --disable-dev-shm-usage "$@"\n' "$T" "$2" > "$1"
  chmod 0755 "$1"
}
# shellcheck disable=SC2013 # one word a revision
for revision in $(cat /src/version/revisions); do
  launcher "$T/browsers/chromium-$revision/chrome-$arch/chrome" "$T/chromium/chromium"
  launcher "$T/browsers/chromium_headless_shell-$revision/chrome-headless-shell-$arch/chrome-headless-shell" \
    "$T/chromium/chromium-headless-shell"
done
launcher "$T/exports/chromium" "$T/chromium/chromium-headless-shell"
