#!/bin/sh
# Starts java with the sandbox's HOME, proxy and CA. See software/java/tool/hook.sh.
jvm=/opt/keelgate/software/java/env/lib/jvm
if [ -n "${HTTPS_PROXY:-}" ]; then
  proxy=${HTTPS_PROXY#*://}
  proxy=${proxy%%/*}
  proxy=${proxy##*@}
  host=${proxy%:*}
  port=${proxy##*:}
  # A proxy without a numeric port is not passed on.
  case "$proxy" in
    *:*) case "$port" in "" | *[!0-9]*) port="" ;; esac ;;
    *) port="" ;;
  esac
  if [ -n "$host" ] && [ -n "$port" ]; then
    set -- "-Dhttps.proxyHost=$host" "-Dhttps.proxyPort=$port" "-Dhttp.proxyHost=$host" "-Dhttp.proxyPort=$port" \
      "-Dhttp.nonProxyHosts=localhost|127.*" "$@"
  fi
fi
if [ -n "${SSL_CERT_FILE:-}" ] && [ -r "${SSL_CERT_FILE:-}" ]; then
  store=/tmp/keelgate-java-$(id -u)-$(cksum < "$SSL_CERT_FILE" | cut -d' ' -f1).p12
  if [ ! -s "$store" ] && cp "$jvm/lib/security/cacerts" "$store.$$" 2>/dev/null; then
    chmod u+w "$store.$$"
    if "$jvm/bin/keytool" -importcert -noprompt -alias keelgate-proxy -file "$SSL_CERT_FILE" \
      -keystore "$store.$$" -storepass changeit > /dev/null 2>&1; then
      mv "$store.$$" "$store"
    else
      rm -f "$store.$$"
    fi
  fi
  if [ -s "$store" ]; then
    set -- "-Djavax.net.ssl.trustStore=$store" -Djavax.net.ssl.trustStorePassword=changeit "$@"
  fi
fi
# Java takes user.home from the password file, not from HOME. A sandbox's HOME is elsewhere, and Maven and Gradle
# keep their repositories under user.home. An option of the caller comes later and wins.
if [ -n "${HOME:-}" ] && [ -d "$HOME" ]; then
  set -- "-Duser.home=$HOME" "$@"
fi
exec "$jvm/bin/java.real" "$@"
