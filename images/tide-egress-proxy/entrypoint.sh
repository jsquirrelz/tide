#!/bin/sh
# entrypoint.sh — renders squid.conf.tmpl into a runtime config and execs
# squid (Phase 57 D-10, T-57-05-01/02/03).
#
# FAIL CLOSED (T-57-05-02): an unset, empty, or fully-unparseable allowlist
# renders ZERO "http_access allow" rules, so the template's terminal
# "http_access deny all" is the only verdict that can ever fire. This script
# must never synthesize a rule that matches everything.
set -eu

TEMPLATE="/etc/squid/squid.conf.tmpl"
RENDERED_DIR="/var/cache/squid"
RENDERED="${RENDERED_DIR}/squid.conf"
ACL_MARKER="# TIDE_EGRESS_ALLOWED_HOSTS_ACL"
PORT_MARKER="# TIDE_EGRESS_PROXY_PORT_LINE"
PROXY_PORT="${TIDE_EGRESS_PROXY_PORT:-3128}"

# Conservative hostname pattern (T-57-05-03): labels of alnum/hyphen, dot
# separated, optional leading dot for a domain-suffix ACL entry (squid
# dstdomain treats ".example.com" as "example.com and all subdomains").
# Rejects whitespace, a URL scheme, a path, and shell metacharacters by
# construction — anything not matching this shape is dropped, not escaped.
HOSTNAME_PATTERN='^\.?[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$'

log() {
  echo "tide-egress-proxy: $*" >&2
}

raw=""
if [ -n "${TIDE_EGRESS_ALLOWED_HOSTS_FILE:-}" ] && [ -f "${TIDE_EGRESS_ALLOWED_HOSTS_FILE}" ]; then
  raw="$(cat "${TIDE_EGRESS_ALLOWED_HOSTS_FILE}")"
elif [ -n "${TIDE_EGRESS_ALLOWED_HOSTS:-}" ]; then
  raw="${TIDE_EGRESS_ALLOWED_HOSTS}"
fi

# Normalize comma-separated entries to one-per-line before splitting.
normalized="$(printf '%s\n' "${raw}" | tr ',' '\n')"

valid_hosts=""
valid_count=0
while IFS= read -r entry; do
  entry="$(printf '%s' "${entry}" | sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//')"
  [ -z "${entry}" ] && continue
  if printf '%s' "${entry}" | grep -Eq "${HOSTNAME_PATTERN}"; then
    valid_hosts="${valid_hosts}${entry} "
    valid_count=$((valid_count + 1))
  else
    log "WARN dropping invalid allowlist entry (whitespace/scheme/path/shell-metachar not permitted): ${entry}"
  fi
done <<EOF
${normalized}
EOF

if [ "${valid_count}" -gt 0 ]; then
  acl_block="acl tide_allowed_dst dstdomain ${valid_hosts}
http_access allow tide_allowed_dst"
  log "allowlist active — ${valid_count} host(s) permitted, all other destinations denied"
else
  acl_block="# TIDE_EGRESS_FAIL_CLOSED: no valid allowlist entries; every request falls through to the terminal deny below"
  log "FAIL CLOSED — TIDE_EGRESS_ALLOWED_HOSTS[_FILE] unset, empty, or fully unparseable; denying ALL outbound egress"
fi

mkdir -p "${RENDERED_DIR}"
awk -v acl_marker="${ACL_MARKER}" -v acl_block="${acl_block}" \
    -v port_marker="${PORT_MARKER}" -v port="${PROXY_PORT}" '
  index($0, acl_marker) { print acl_block; next }
  index($0, port_marker) { print "http_port " port; next }
  { print }
' "${TEMPLATE}" > "${RENDERED}"

# render-only: used by the build-time / CI acceptance check to inspect the
# rendered config without starting squid (which would block in foreground).
if [ "${1:-}" = "render-only" ]; then
  cat "${RENDERED}"
  exit 0
fi

# Any other args pass straight through to squid (e.g. --version, -h) without
# requiring a valid runtime config to exist first.
if [ "$#" -gt 0 ]; then
  exec squid "$@"
fi

# Squid sizes its descriptor table from the open-file limit, about 0.6 KB per
# descriptor. Container runtimes that leave the limit near 2^30 would have it
# reserve hundreds of gigabytes and die before listening.
MAX_OPEN_FILES=65536
open_files="$(ulimit -n)"
if [ "${open_files}" = "unlimited" ] || [ "${open_files}" -gt "${MAX_OPEN_FILES}" ]; then
  ulimit -n "${MAX_OPEN_FILES}"
fi

exec squid -N -f "${RENDERED}"
