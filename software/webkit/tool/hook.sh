# Playwright's WebKit with the libraries it needs beside it. Playwright starts pw_run.sh.
# shellcheck shell=bash
. /src/desktop.sh
desktop_libs
mkdir -p "$T/browsers"
cp -a "$DL"/unpack/. "$T/browsers/"
for script in "$T"/browsers/webkit-*/pw_run.sh; do
  sed -i "1a . $T/env.sh" "$script"
done
