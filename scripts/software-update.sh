#!/usr/bin/env bash
# Refreshes what the software catalogue pins: the lock files of every tool under software/ and the digests of the
# service images in services.yaml. Review the change before you commit it.
#
# Usage: scripts/software-update.sh [NAME[/VERSION]...]   (tools; none means every tool and the service digests)
#        scripts/software-update.sh --services            (the service digests only)
# Needs docker and python3. A lock moves within the version that conda.txt, sources.txt or debs.txt allows: raise the
# version there first to move further. The Debian packages come from the snapshot named in software/debian-snapshot.

set -euo pipefail
CDPATH='' cd -- "$(dirname "$0")/.."
exec python3 scripts/software_lock.py "$@"
