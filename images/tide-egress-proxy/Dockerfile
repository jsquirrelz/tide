# syntax=docker/dockerfile:1
# Build the tide-egress-proxy forward-proxy image (Phase 57 D-10, MIG-01/T-57-05-*).
# Invoked from REPO ROOT:
#   docker build -t ghcr.io/jsquirrelz/tide-egress-proxy:test \
#                -f images/tide-egress-proxy/Dockerfile .
#
# Default backend for the write-capable authoring image's bash/gate-command
# egress control (D-10): standard K8s NetworkPolicy is strictly L3/L4 and
# cannot express hostname/FQDN allowlisting (NPEP-133 still in progress), so
# a real forward proxy resolves DNS itself, at request time, and enforces a
# hostname ACL that stays correct as a SaaS IP rotates. Squid is the
# researched default (any equivalent supporting hostname ACLs + request-time
# DNS resolution is acceptable) — pinned to squid=6.12-r0 from Alpine's own
# v3.21 package repository (apk policy confirmed, no third-party apt/apk
# sources, no curl-to-shell).
#
# Single-stage: no compile step, package install only.
FROM alpine:3.21@sha256:48b0309ca019d89d40f670aa1bc06e426dc0931948452e8491e3d65087abc07d

RUN apk add --no-cache squid=6.12-r0

# squid's own package already creates uid/gid 31 (squid) and owns
# /var/cache/squid + /var/log/squid — reuse that identity rather than
# minting a new one. /var/cache/squid is the single writable path: the
# rendered runtime config AND squid's (deny-all) cache dir both live there,
# so the chart can mount one emptyDir over it and keep
# readOnlyRootFilesystem: true satisfiable everywhere else.
COPY images/tide-egress-proxy/squid.conf.tmpl /etc/squid/squid.conf.tmpl
COPY --chmod=755 images/tide-egress-proxy/entrypoint.sh /usr/local/bin/entrypoint.sh

EXPOSE 3128

# Run as non-root uid 31 (squid) — not 0.
USER 31:31

ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
