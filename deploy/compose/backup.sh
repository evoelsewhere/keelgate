#!/bin/sh
# Backs up an install into one encrypted file, and restores it. `make backup` and `make restore` run it, and
# README.md (Back up and restore) says what the file holds.
#
#   backup.sh backup
#   backup.sh restore <file> [--replace] [--lost-keys]
#
# Settings, from the environment or .env:
#   KEELGATE_BACKUP_PASSPHRASE_FILE  a file only its owner can read, with the passphrase in its first line. Without it the
#                                    passphrase is typed.
#   KEELGATE_BACKUP_DIR              where the files go (default: backups, next to this script)
#   KEELGATE_BACKUP_KEEP             how many of its own files a backup keeps (default: 7)
#
# The passphrase goes to the container through its standard input. It is never an argument or an environment variable.
set -eu
umask 077

here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
made='keelgate-[0-9]{8}T[0-9]{6}Z\.tar\.age'
passphrase='' settings='' step='' partial='' tmp=''

# A terminal that is gone takes no text, which is no reason to stop.
say() { printf '%s\n' "$*" || true; }
note() { printf 'backup.sh: %s\n' "$*" >&2 || true; }
fail() { note "$*"; exit 1; }

compose() { (cd "$here" && exec docker compose --progress quiet "$@"); }
# The migrate image, with the registry and the tenant CAs and without a network.
tool() { compose run --rm --no-deps -T backup "$@"; }
# sql <database> <statement>
sql() {
  compose exec -T postgres psql -X -q -t -A -v ON_ERROR_STOP=1 -U keelgate -d "$1" \
    -c 'SET client_min_messages = warning' -c "$2" </dev/null
}

# setting <name> <default>: the environment wins over .env, as it does for Compose.
setting() {
  value=$(printf '%s\n' "$settings" | sed -n "s/^$1=//p" | tail -n 1)
  printf '%s' "${value:-$2}"
}

# in_bundle <path>: Compose reads a relative path from the folder of compose.yaml.
in_bundle() { case $1 in /*) printf '%s' "$1" ;; *) printf '%s/%s' "$here" "$1" ;; esac; }

ask() {
  printf '%s: ' "$1" >&2
  stty -echo
  IFS= read -r answer || answer=''
  stty echo
  printf '\n' >&2
}

read_passphrase() {
  file=$(setting KEELGATE_BACKUP_PASSPHRASE_FILE '')
  if [ -n "$file" ]; then
    [ -f "$file" ] && [ -r "$file" ] || fail "cannot read KEELGATE_BACKUP_PASSPHRASE_FILE ($file)"
    [ "$(ls -ldL -- "$file" | cut -c5-10)" = ------ ] || fail "others can read $file. Run: chmod 600 $file"
    IFS= read -r passphrase <"$file" || [ -n "$passphrase" ] || fail "$file is empty"
  elif [ -t 0 ]; then
    ask 'Passphrase of the backup'
    passphrase=$answer
    if [ "$1" = twice ]; then
      ask 'The same again'
      [ "$answer" = "$passphrase" ] || fail 'the two passphrases differ'
    fi
  else
    fail 'there is no passphrase: set KEELGATE_BACKUP_PASSPHRASE_FILE, or run this in a terminal'
  fi
  [ -n "$passphrase" ] || fail 'the passphrase is empty'
  [ "$1" = once ] || [ "${#passphrase}" -ge 12 ] || fail 'the passphrase needs 12 characters or more'
}

# opened <file> <command>...: runs the tool on a backup file.
opened() {
  source=$1
  shift
  { printf '%s\n' "$passphrase" && cat -- "$source"; } | tool "$@"
}

keep_elsewhere() {
  cat <<'KEYS' || true
Keep these somewhere else than the backups. They are not in the file:
  the passphrase                    without it nobody can open the file
  KEELGATE_SECRETS_ENCRYPTION_KEY   opens the credentials saved in the console
  KEELGATE_TRIGGERS_ENCRYPTION_KEY  opens the signing secrets of webhook sources
  KEELGATE_HOST                     webhook addresses and sign-in redirects name it
These may be new on another host. A new signing key or BFF_SESSION_SECRET signs everyone out:
  DB_PASSWORD, REDIS_PASSWORD, BFF_SESSION_SECRET, the signing key, the component credentials
KEYS
}

# ---------------------------------------------------------------------------------------------------------------------
# Backup
# ---------------------------------------------------------------------------------------------------------------------

migrations() {
  sql keelgate "SELECT string_agg(version_id::text, ',' ORDER BY version_id) FROM goose_db_version WHERE is_applied AND version_id > 0"
}

# The certificate and its key as the ingress has them, in one line of base64. Docker keeps no log of an exec.
certificate() {
  { compose exec -T ingress tar -chf - -C /etc/haproxy/tls tls.pem tls.pem.key </dev/null 2>/dev/null ||
    compose run --rm --no-deps -T --entrypoint tar ingress -chf - -C /etc/haproxy/tls tls.pem tls.pem.key </dev/null; } |
    base64 | tr -d '\n'
}

# dump <migrations>: the database, and a last line only when pg_dump finished and no migration ran meanwhile.
dump() {
  compose exec -T -e "PGAPPNAME=keelgate-backup-$$" postgres pg_dump -U keelgate -d keelgate -Fc </dev/null &&
    [ "$(migrations)" = "$1" ] && printf '\nkeelgate-dump-complete\n'
}

# Ends the dump of this backup, which nobody reads any more, and takes in what it still sends. Docker Desktop never ends
# a container whose reader is gone.
end_dump() {
  sql postgres "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE application_name = 'keelgate-backup-$$'" >/dev/null 2>&1 || true
  cat >/dev/null
}

backup() {
  settings=$(compose config --environment)
  dir=$(setting KEELGATE_BACKUP_DIR "$here/backups")
  keep=$(setting KEELGATE_BACKUP_KEEP 7)
  case $keep in '' | *[!0-9]* | 0*) fail "KEELGATE_BACKUP_KEEP is a number from 1, not $keep" ;; esac
  mkdir -p -- "$dir"
  dir=$(CDPATH='' cd -- "$dir" && pwd)
  read_passphrase twice

  applied=$(migrations) || fail 'cannot read the database. Is Postgres running (docker compose up -d --wait postgres)?'
  tls=$(certificate) || tls=''
  [ -n "$tls" ] || note 'cannot read the TLS certificate. The backup goes on without it.'

  # What a backup that was killed left behind. A backup at work is younger.
  find "${dir:?}" -maxdepth 1 -type f -name 'keelgate-[0-9]*Z.tar.age.partial' -mtime +0 -delete
  at=$(date -u +%Y%m%dT%H%M%SZ)
  name=keelgate-$at.tar.age
  (set -C && : >"$dir/$name.partial") 2>/dev/null || fail "another backup is being written to $dir"
  partial=$dir/$name.partial

  tries=0
  while :; do
    tries=$((tries + 1))
    files=$(tool fingerprint </dev/null) || fail 'cannot read the registry. There is no new backup.'
    status=0
    { printf '%s\n%s\n' "$passphrase" "$tls" && dump "$applied"; } |
      (tool create "$files" "$applied" >"$partial" || { code=$?; end_dump; exit "$code"; }) || status=$?
    [ "$status" -ne 0 ] || break
    # 3: something was applied at the moment of the snapshot.
    [ "$status" -eq 3 ] && [ "$tries" -lt 3 ] || fail 'the backup failed. There is no new file.'
    sleep 2
  done
  opened "$partial" verify || fail 'the new file cannot be read back. It was deleted.'
  sync

  # Listed first: a file that is whole and not listed would never be deleted.
  printf '%s\n' "$name" >>"$dir/.keelgate-backups"
  mv -- "$partial" "$dir/$name"
  partial=''
  # The settings of the console show it. The backup is whole without this.
  tool record "$at" </dev/null || note 'cannot note the backup for the settings of the console'
  rotate
  say "Backup: $dir/$name ($(wc -c <"$dir/$name" | tr -d ' ') bytes, read back whole)"
  keep_elsewhere
}

# Deletes the oldest files above $keep. Only a file this command listed in $dir/.keelgate-backups is ever deleted.
rotate() {
  present=$(grep -Ex -- "$made" "$dir/.keelgate-backups" | sort -u | while IFS= read -r one; do
    if [ -f "$dir/$one" ] && [ ! -L "$dir/$one" ]; then say "$one"; fi
  done)
  spare=$(($(say "$present" | wc -l) - keep))
  [ "$spare" -gt 0 ] || return 0
  say "$present" | head -n "$spare" | while IFS= read -r one; do
    # The clock of the host may have gone back.
    [ "$one" != "$name" ] || continue
    rm -f -- "${dir:?}/${one:?}"
    say "Deleted the old backup $one"
  done
}

# ---------------------------------------------------------------------------------------------------------------------
# Restore
# ---------------------------------------------------------------------------------------------------------------------

# Files on this host that the services do not start without.
missing_files() {
  key=$(in_bundle "$(setting KEELGATE_SIGNING_KEY_FILE ../../secrets/signing.key)")
  [ -f "$key" ] || say "the signing key $key: copy the old one, or make one with openssl genrsa -out $key 4096 and chmod 644 $key"
  verifier=$(in_bundle "$(setting KEELGATE_COMPONENT_VERIFIER_FILE ../../secrets/component-credentials.json)")
  config=$(in_bundle "$(setting KEELGATE_CONFIG_CREDENTIAL_FILE ../../secrets/config.credential)")
  components=$(in_bundle "$(setting KEELGATE_COMPONENT_CREDENTIALS_DIR ../../secrets/components)")
  [ -f "$verifier" ] && [ -f "$config" ] && [ -d "$components" ] ||
    say "the component credentials ($verifier, $config, $components): write them with gen-component-credentials.sh"
}

# state says after a failure what the install runs on, and how to go on.
state() {
  case $step in
    check) note 'Nothing was changed.' ;;
    load) note 'Nothing was changed: the install still has its own data. A half loaded copy, the database keelgate_restore, stays until the next restore.' ;;
    stop) note 'The data of the install was not changed, and its services may be stopped. To go on without the backup: docker compose up -d --wait' ;;
    swap)
      if ! swapped=$(sql postgres "SELECT count(*) FROM pg_database WHERE datname = 'keelgate_before_restore'" 2>/dev/null); then
        note 'It is not known whether the database was replaced, since Postgres does not answer. Do not start the services. Start Postgres and run the same restore again with REPLACE=1.'
      elif [ "$swapped" = 0 ]; then
        note 'The data of the install was not changed, and its services are stopped. To go on without the backup: docker compose up -d --wait'
      else
        note 'The restore is HALF DONE. The database is the one of the backup; the registry, the tenant CAs and the certificate may still be the old ones.'
        note 'Do not start the services. Run the same restore again with REPLACE=1. The old database is kept as keelgate_before_restore until then.'
      fi
      ;;
    start)
      note 'All data of the backup is in place, but the services did not start. Look at docker compose ps and docker compose logs, then run docker compose up -d --wait.'
      note 'The old database is kept as keelgate_before_restore. The next restore deletes it, or: docker compose exec postgres dropdb -U keelgate keelgate_before_restore'
      ;;
  esac
}

# find_certificate notes where the certificate goes, and takes it out of the backup when this host has none.
find_certificate() {
  cert=$(in_bundle "$(setting KEELGATE_TLS_CERT ../../secrets/tls.crt)")
  cert_key=$(in_bundle "$(setting KEELGATE_TLS_KEY ../../secrets/tls.key)")
  if [ -f "$cert" ] && [ -f "$cert_key" ]; then return 0; fi
  if [ -e "$cert" ] || [ -e "$cert_key" ]; then
    note "this host has only one of $cert and $cert_key"
    return 1
  fi
  if ! opened "$archive" cat tls/tls.crt >"$tmp/tls.crt" || ! opened "$archive" cat tls/tls.key >"$tmp/tls.key"; then
    note "this host has no certificate at $cert either"
    return 1
  fi
}

restore() {
  [ $# -gt 0 ] && [ -n "$1" ] || fail 'name the file: make restore FILE=backups/keelgate-....tar.age'
  archive=$1 replace='' lost_keys=''
  shift
  for flag; do
    case $flag in
      --replace) replace=$flag ;;
      --lost-keys) lost_keys=$flag ;;
      *) fail "unknown option $flag" ;;
    esac
  done
  case $archive in /*) ;; *) archive=$PWD/$archive ;; esac
  [ -f "$archive" ] && [ -r "$archive" ] || fail "cannot read $archive"
  settings=$(compose config --environment)
  read_passphrase once

  step='check'
  refused=''
  # shellcheck disable=SC2086 # each is one flag or nothing
  opened "$archive" check $replace $lost_keys || refused=1
  missing=$(missing_files)
  if [ -n "$missing" ]; then
    note 'this host has not'
    printf '%s\n' "$missing" | sed 's/^/  /' >&2
    refused=1
  fi
  [ -z "$refused" ] || exit 1
  tmp=$(mktemp -d)
  find_certificate || exit 1

  compose up -d --wait postgres
  tables=$(sql keelgate "SELECT count(*) FROM pg_tables WHERE schemaname = 'public'")
  if [ "$tables" -gt 0 ] && [ -z "$replace" ]; then
    fail "this install has data (a database with $tables tables). REPLACE=1 deletes it and puts the backup in its place."
  fi

  step='load'
  say 'Loading the database beside the one in use...'
  sql postgres 'DROP DATABASE IF EXISTS keelgate_restore'
  sql postgres 'CREATE DATABASE keelgate_restore TEMPLATE template0'
  broken=$({ { opened "$archive" cat postgres || say file >&3; } |
    (compose exec -T postgres pg_restore -U keelgate -d keelgate_restore --no-owner --no-acl --exit-on-error --single-transaction >&2 ||
      { say database >&3; cat >/dev/null; }); } 3>&1)
  [ -z "$broken" ] || fail 'the database could not be loaded'

  step='stop'
  running=$(compose ps --services | grep -vx postgres || true)
  if [ -n "$running" ]; then
    say 'Stopping the services...'
    # shellcheck disable=SC2086 # a list of service names
    compose stop $running
  fi
  # Gives the volumes of a new host to the user the services run as.
  compose run --rm --no-deps -T render-config </dev/null
  opened "$archive" stage

  step='swap'
  sql postgres 'DROP DATABASE IF EXISTS keelgate_before_restore'
  # One transaction: either both names change or none.
  sql postgres 'ALTER DATABASE keelgate RENAME TO keelgate_before_restore; ALTER DATABASE keelgate_restore RENAME TO keelgate'
  tool swap </dev/null
  if [ -f "$tmp/tls.key" ]; then
    mkdir -p -- "$(dirname -- "$cert")" "$(dirname -- "$cert_key")"
    cp -- "$tmp/tls.key" "$cert_key"
    cp -- "$tmp/tls.crt" "$cert"
    chmod 644 "$cert"
    say "Wrote the certificate to $cert and its key to $cert_key"
  fi

  step='start'
  say 'Starting the services, which migrates an older database...'
  compose up -d --wait
  sql postgres 'DROP DATABASE IF EXISTS keelgate_before_restore'
  step=''
  say "Restored $archive"
  say 'What happened after the backup is gone: check access that was revoked since, and deliveries that waited then are sent again.'
}

finish() {
  code=$?
  trap - EXIT
  [ ! -t 0 ] || stty echo
  [ -z "$partial" ] || rm -f -- "${partial:?}"
  [ -z "$tmp" ] || rm -rf -- "${tmp:?}"
  [ "$code" -eq 0 ] || state
  exit "$code"
}
trap finish EXIT
# A lost connection to the host stops neither a backup nor a restore. Docker inherits this.
trap '' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

command=${1:-}
[ $# -eq 0 ] || shift
case $command in
  backup) backup ;;
  restore) restore "$@" ;;
  *) fail 'usage: backup.sh backup | backup.sh restore <file> [--replace] [--lost-keys]' ;;
esac
