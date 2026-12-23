# Only the clients of the server package.
# shellcheck shell=bash
rm -rf "${T:?}"/env/bin/postgres "${T:?}"/env/bin/initdb "${T:?}"/env/bin/pg_upgrade "${T:?}"/env/include
