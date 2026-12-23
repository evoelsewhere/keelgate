# The Go release from go.dev, as the sandbox base image installs it.
# shellcheck shell=bash
mkdir -p "$T/env/bin"
cp -a "$DL/unpack/go" "$T/env/go"
rm -rf "${T:?}/env/go/test" "${T:?}/env/go/api" "${T:?}/env/go/doc"
ln -s ../go/bin/go ../go/bin/gofmt "$T/env/bin/"
