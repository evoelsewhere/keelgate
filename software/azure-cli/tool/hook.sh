# Microsoft's package, which carries its own Python in /opt/az.
# shellcheck shell=bash
mkdir -p "$T/env"
cp -a "$DL/root/opt/az" "$T/env/az"
printf '#!/bin/sh\nAZ_INSTALLER=DEB exec %s/env/az/bin/python3 -Im azure.cli "$@"\n' "$T" > "$T/exports/az"
chmod 0755 "$T/exports/az"
