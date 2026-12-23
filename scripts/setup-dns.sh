#!/usr/bin/env bash
# =============================================================================
# setup-dns.sh — Verify DNS for *.local.keelgate.evoelsewhere.asia
#
# With a real wildcard DNS record (*.local.keelgate.evoelsewhere.asia → 127.0.0.1),
# no local DNS tooling is needed — the OS resolves it like any other domain.
#
# This script verifies that the DNS record is in place and reachable.
# If it isn't, it prints instructions for adding the record.
#
# Prerequisites (one-time, done in your DNS provider):
#   Type: A
#   Name: *.local
#   Value: 127.0.0.1
#   TTL: 60
# =============================================================================
set -euo pipefail

GREEN="\033[32m"
YELLOW="\033[33m"
BLUE="\033[36m"
RED="\033[31m"
RESET="\033[0m"

info()  { echo -e "${BLUE}▶ $*${RESET}"; }
ok()    { echo -e "${GREEN}✓ $*${RESET}"; }
warn()  { echo -e "${YELLOW}⚠ $*${RESET}"; }
die()   { echo -e "${RED}✗ $*${RESET}" >&2; exit 1; }

APEX="local.keelgate.evoelsewhere.asia"
WILDCARD_TEST="dex.local.keelgate.evoelsewhere.asia"

info "Checking DNS for *.${APEX}..."

# Use a public resolver to bypass stale router/ISP caches during verification.
# The system resolver picks up changes once router TTLs expire naturally.
WILDCARD_IP=$(dig +short "${WILDCARD_TEST}" @8.8.8.8 2>/dev/null | head -1)
APEX_IP=$(dig +short "${APEX}" @8.8.8.8 2>/dev/null | head -1)

MISSING=()
[[ "${WILDCARD_IP}" != "127.0.0.1" ]] && MISSING+=("wildcard")
[[ "${APEX_IP}"     != "127.0.0.1" ]] && MISSING+=("apex")

if [[ ${#MISSING[@]} -eq 0 ]]; then
  ok "${APEX} → 127.0.0.1  ✓"
  ok "*.${APEX} → 127.0.0.1  ✓"
else
  echo ""
  echo -e "${RED}Missing DNS records in your keelgate.evoelsewhere.asia provider:${RESET}"
  echo ""
  if [[ " ${MISSING[*]} " == *" wildcard "* ]]; then
    echo "  Type: A  |  Name: *.local  |  Value: 127.0.0.1  |  TTL: 60"
    echo "    covers: dex.local.keelgate.evoelsewhere.asia, api.local.keelgate.evoelsewhere.asia, ..."
  fi
  if [[ " ${MISSING[*]} " == *" apex "* ]]; then
    echo "  Type: A  |  Name: local    |  Value: 127.0.0.1  |  TTL: 60"
    echo "    covers: local.keelgate.evoelsewhere.asia (frontend)"
  fi
  echo ""
  die "Add the missing record(s) above, then re-run: make setup-dns"
fi

# A custom API host must reach this machine too. A warning only: a hosts file entry is invisible to dig.
API_NAME="${KEELGATE_API_HOST:-}"
API_NAME="${API_NAME%:*}"
if [[ -n "${API_NAME}" ]]; then
  if [[ "$(dig +short "${API_NAME}" @8.8.8.8 2>/dev/null | tail -1)" == "127.0.0.1" ]]; then
    ok "${API_NAME} → 127.0.0.1  ✓"
  else
    warn "KEELGATE_API_HOST: ${API_NAME} does not resolve to 127.0.0.1 in public DNS. Add an A record or a hosts file entry."
  fi
fi

echo ""
echo -e "${GREEN}══════════════════════════════════════════════════${RESET}"
echo -e "${GREEN}  DNS for *.local.keelgate.evoelsewhere.asia is ready   ${RESET}"
echo -e "${GREEN}══════════════════════════════════════════════════${RESET}"
echo ""
echo "  No local DNS tooling required — resolves via public DNS."
echo ""
echo "  Test:  dig +short dex.local.keelgate.evoelsewhere.asia"
echo "  Dex:   https://dex.local.keelgate.evoelsewhere.asia:5556/dex"
echo ""
