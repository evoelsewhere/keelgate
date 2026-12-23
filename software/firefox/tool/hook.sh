# Playwright's Firefox with the libraries it needs beside it.
# shellcheck shell=bash
# shellcheck source=/dev/null
. /src/desktop.sh
desktop_libs
mkdir -p "$T/browsers"
cp -a "$DL"/unpack/. "$T/browsers/"
for dir in "$T"/browsers/firefox-*; do
  wrap_in_place "$dir/firefox/firefox"
  ln -sf "../browsers/${dir##*/}/firefox/firefox" "$T/exports/firefox"
done
