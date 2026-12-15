# Stage 1: Build
FROM golang:1.26.12-alpine@sha256:e48d0fb2a2d1aa6959b08cc4424ac6ec0f166af3812b6beec13b56dfc401c674 AS builder

# DL3018 suppressed: Alpine's repo retains only the latest of each package, and
# the runtime stage deliberately runs `apk upgrade` for CVE freshness (see
# below), so pinning apk versions would be counterproductive and break on the
# next Alpine bump. Reproducibility is anchored by the digest-pinned base image.
# hadolint ignore=DL3018
RUN apk add --no-cache git

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG VERSION=dev
ARG COMMIT=unknown
ARG DATE=unknown

RUN CGO_ENABLED=0 go build \
    -ldflags "-X github.com/elevarq/signals/internal/safety.Version=${VERSION} \
              -X github.com/elevarq/signals/internal/safety.Commit=${COMMIT} \
              -X github.com/elevarq/signals/internal/safety.BuildDate=${DATE}" \
    -o /out/signals ./cmd/signals

RUN CGO_ENABLED=0 go build \
    -ldflags "-X github.com/elevarq/signals/internal/safety.Version=${VERSION} \
              -X github.com/elevarq/signals/internal/safety.Commit=${COMMIT} \
              -X github.com/elevarq/signals/internal/safety.BuildDate=${DATE}" \
    -o /out/signalsctl ./cmd/signalsctl

# Stage 2: Runtime
FROM alpine:3.22@sha256:5291449c3df73caf6ed85e649dec1b9e818b39a5d8c871e97afc13e9cd5e8fa8

# Static OCI image labels so a locally built image is self-describing. The
# release workflow's metadata-action re-applies these (plus dynamic
# revision/created/version) at push time with identical values — keep them in
# sync with .github/workflows/release.yml.
LABEL org.opencontainers.image.title="signals" \
      org.opencontainers.image.description="Open-source PostgreSQL diagnostic signal collector — local-first, no data egress." \
      org.opencontainers.image.licenses="BSD-3-Clause" \
      org.opencontainers.image.vendor="Elevarq" \
      org.opencontainers.image.url="https://github.com/Elevarq/signals" \
      org.opencontainers.image.source="https://github.com/Elevarq/signals" \
      org.opencontainers.image.documentation="https://github.com/Elevarq/signals/blob/main/README.md"

# apk upgrade pulls the latest patched base packages (e.g. openssl/libcrypto3/
# libssl3) from the 3.21 repo, so the release Trivy gate isn't blocked by a
# base-image HIGH that Alpine has already fixed but the pinned digest predates
# (Signals#480-adjacent; v1.5.1 was blocked by CVE-2026-75804/-84782, openssl
# fixed in 3.3.7-r2 while the pinned base carried 3.3.7-r1). DL3018 is suppressed
# for the same reason: `apk upgrade` + digest-pinned base is our freshness model,
# so pinning apk versions would fight it and break on the next Alpine bump.
# Runtime identity (runtime-identity.md, #1036 / epic #1014): uid/gid
# 10001:10001 is the image DEFAULT identity, never mandatory — any non-root
# `user: <uid>:<gid>` must work. Shared-storage access rides on ONE
# configurable share group (default GID 2000, `elevarq-share`); the default
# user is a member so the zero-config deployment works, and a custom identity
# joins via `group_add`. The baked GID 2000 is only the DEFAULT: a non-default
# share GID is re-provisioned by the install-time one-shot init (RID-R005),
# never assumed by runtime code.
# hadolint ignore=DL3018
RUN apk upgrade --no-cache \
    && apk add --no-cache tini ca-certificates \
    && addgroup -g 2000 elevarq-share \
    && adduser -D -u 10001 signals \
    && adduser signals elevarq-share

COPY --from=builder /out/signals /usr/local/bin/signals
COPY --from=builder /out/signalsctl /usr/local/bin/signalsctl

# Healthcheck probe that honors the configured API port (Elevarq/Signals#474).
# A hardcoded :8081 probe reports a working collector `unhealthy` whenever the
# operator changes api.port; healthcheck.sh derives the port from
# SIGNALS_LISTEN_ADDR at run time (default 8081).
COPY --chmod=0755 deploy/docker/healthcheck.sh /usr/local/bin/healthcheck.sh

# /data joins the share-group model (RID-R005, #1036): owned by the default
# identity + the share group, setgid group-writable 2770, NO world bits. A
# fresh named volume copies this ownership, so the default identity works with
# zero config and ANY selected non-root identity works via `group_add` the
# share group. Store files inside remain 0600 owner-only (SAR-R001), so group
# directory access never exposes snapshot or key contents.
RUN mkdir -p /data && chown signals:elevarq-share /data && chmod 2770 /data
VOLUME /data

USER signals
# Container listener default (Elevarq/Signals JKL inbound-connectivity fix). The
# daemon binary defaults to 127.0.0.1:8081 — correct for a bare-metal install,
# but in a container that loopback is unreachable from the host or another
# machine, so a plain `docker run` without this override starts healthy yet
# refuses every inbound connection (the exact JKL failure). In a container the
# network namespace is the isolation boundary and the host controls exposure via
# port publishing, so the container default is all-interfaces. An operator can
# still override SIGNALS_LISTEN_ADDR; the binary's bare-metal default is
# unchanged.
ENV SIGNALS_LISTEN_ADDR=0.0.0.0:8081
# EXPOSE documents the default listener; the actual port follows
# SIGNALS_LISTEN_ADDR / chart api.port at run time (see healthcheck.sh).
EXPOSE 8081

HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
  CMD ["/usr/local/bin/healthcheck.sh"]

ENTRYPOINT ["tini", "--"]
CMD ["signals"]
