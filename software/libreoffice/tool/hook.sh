# The Document Foundation's build, which runs from any folder, with the Debian libraries it needs.
# shellcheck shell=bash
# shellcheck source=/dev/null
. /src/desktop.sh
desktop_libs
cp -a "$DL"/root/opt/libreoffice* "$T/app"
rm -rf "${T:?}/app/help" "${T:?}/app/readmes" "${T:?}/app/share/gallery" "${T:?}/app/share/template"
for command in soffice libreoffice; do
  printf '#!/bin/sh\n. %s/env.sh\nexec %s/app/program/soffice "$@"\n' "$T" "$T" > "$T/exports/$command"
  chmod 0755 "$T/exports/$command"
done
