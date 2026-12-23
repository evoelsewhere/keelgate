# conda-forge puts the dotnet command beside the SDK, not in bin/. It finds the SDK from where it really is.
# shellcheck shell=bash
mkdir -p "$T/env/bin"
[ -x "$T/env/lib/dotnet/dotnet" ] || { echo "no dotnet in env/lib/dotnet" >&2; exit 1; }
ln -sf ../lib/dotnet/dotnet "$T/env/bin/dotnet"
