#!/bin/sh
# Stands in for docker in the tests of deploy/compose/backup.sh. It notes each call and the environment, runs the backup
# command for real, and answers for the containers. A file in $FAKE named like a step makes that step fail.
printf '%s\n' "$*" >>"$FAKE/calls"
env >>"$FAKE/seen-environment"
failing() { if [ -e "$FAKE/fail-$1" ]; then echo "$1 fails" >&2; exit 1; fi; }
case "$*" in
  *' config --environment') cat "$FAKE/environment" ;;
  *' -T backup '*)
    while [ "$1" != backup ]; do shift; done
    shift
    failing "$1"
    if [ "$1" = create ] && [ -e "$FAKE/change-registry" ]; then
      rm "$FAKE/change-registry"
      echo changed >"$FAKE/registry/new.yaml"
    fi
    BACKUP_TOOL=1 exec "$TOOL" "$@"
    ;;
  *' ingress '*) failing certificate && tar -cf - -C "$FAKE/tls" tls.pem tls.pem.key ;;
  *' pg_dump '*)
    printf 'PGDMP the start'
    while [ -e "$FAKE/hang" ]; do touch "$FAKE/hanging" && sleep 0.05; done
    failing pg_dump
    printf ' and the end'
    ;;
  *' pg_restore '*) cat >"$FAKE/loaded" && failing pg_restore ;;
  *goose_db_version*) cat "$FAKE/migrations" ;;
  *pg_tables*) cat "$FAKE/tables" ;;
  *'RENAME TO'*) failing rename && touch "$FAKE/renamed" ;;
  *'FROM pg_database'*) if [ -e "$FAKE/renamed" ]; then echo 1; else echo 0; fi ;;
  *' ps --services') printf 'agents\npostgres\nidentity\n' ;;
  *' up -d --wait') failing up ;;
esac
