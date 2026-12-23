# Only the client of the server package.
# shellcheck shell=bash
rm -f "${T:?}"/env/bin/redis-server "${T:?}"/env/bin/redis-sentinel "${T:?}"/env/bin/redis-check-* "${T:?}"/env/bin/redis-benchmark
