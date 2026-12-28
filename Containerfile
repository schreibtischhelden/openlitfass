# openLitfass runtime image: one compiled binary (fetch, build-site, serve)
# plus the core frontend, nothing else. An instance's workflow runs this
# image against its own checked-out instance directory - see
# https://docs.openlitfass.org/?page=setup.
#
# Build context is the repository root:
#   docker build -t openlitfass -f Containerfile .
# CI: .github/workflows/image.yml (multi-arch amd64/arm64, ghcr.io).
#
# Both base images are pinned by tag and digest, so a moved tag does not
# change the build unnoticed. Dependabot (docker, directory /) proposes new
# digests and tags. By hand: docker buildx imagetools inspect <image>:<tag>
# and use the Digest of the index.
# The build stage carries the full Go version: it must be the one of the test
# image in scripts/check-tools/Dockerfile (scripts/check.sh smoke compares).

# The build stage always runs on the build machine's own architecture and
# cross-compiles for the target (Go needs no emulation for that) - much
# faster than compiling under QEMU for arm64.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
ARG TARGETOS=linux
ARG TARGETARCH
ARG VERSION=dev
ARG COMMIT=unknown
ARG COMMIT_TIME=unknown
ARG BUILD_TIME=unknown
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/cmd/ cmd/
COPY backend/internal/ internal/
# CGO_ENABLED=0: fully static binary, no libc dependency.
# -trimpath -ldflags="-s -w": drop local build paths and debug symbols.
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w \
      -X openlitfass/backend/internal/settings.Version=$VERSION \
      -X openlitfass/backend/internal/settings.Commit=$COMMIT \
      -X openlitfass/backend/internal/settings.CommitTime=$COMMIT_TIME \
      -X openlitfass/backend/internal/settings.BuildTime=$BUILD_TIME" \
      -o /out/openlitfass ./cmd/openlitfass
# One binary for all commands: it runs the one it is called as.
WORKDIR /out
RUN for cmd in fetch build-site serve; do ln -s openlitfass "$cmd"; done

# Runtime stage. Deliberately alpine, not scratch: `docker run … sh -c`
# and the HEALTHCHECK need busybox (sh, wget). Nothing else: no git and no
# nodejs. The tools never call git, and instance workflows start the image
# with `docker run` and commit on the runner. Using the image as a job
# container for JavaScript actions (actions/checkout) needs an image of
# one's own with git and nodejs on top.
#
# No tzdata package needed: internal/model embeds the IANA timezone database
# at compile time (blank `time/tzdata` import).
#
# apk upgrade: the base image is rebuilt only now and then, so security
# fixes for its own packages (busybox, OpenSSL, ...) would otherwise only
# arrive with the next alpine release.
FROM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS runtime
RUN apk upgrade --no-cache && apk add --no-cache ca-certificates
# The directory, not its files: that keeps the symlinks.
COPY --from=build /out/ /usr/local/bin/
COPY web/ /opt/openlitfass/web/
# The licence texts of the project and of what is compiled into the binary.
COPY LICENSE backend/THIRD-PARTY-NOTICES.txt /usr/share/licenses/openlitfass/
LABEL org.opencontainers.image.title="openLitfass" \
      org.opencontainers.image.licenses="MIT" \
      org.opencontainers.image.description="Die digitale Litfaßsäule für deinen Kiez: fetch + build-site"

# Default: run one instance self-contained - mount the instance directory
# at /instance; the site is served on 8080 and refreshed every 6 hours
# (OL_FETCH_INTERVAL or instance.json fetchIntervalMinutes). CI workflows call
# `fetch` / `build-site` explicitly.
WORKDIR /instance
EXPOSE 8080
# The image sets no ENV defaults at all: an OL_ variable overrides the same
# setting in instance.json (staticPages, sitemap, httpCache, ...), so a
# baked-in default would hide it. The tools find the frontend at the
# built-in /opt/openlitfass/web (OL_WEB_DIR or -web override it) and
# serve opens the health listener on 127.0.0.1:8081 unless OL_HEALTH_ADDR
# is set.
# Optional: OL_METRICS_ADDR=:9090 serves /metrics and the detailed /healthz on
# their own port (do not publish it). Without it neither is served; /healthz
# on 8080 only says whether the site is up.
# Optional: OL_METRICS=false or OL_DETAILED_STATUS=false switches one of the
# two off on that port (overrides instance.json "metrics" /
# "detailedStatus"); with both off the port is not opened.
# Optional: OL_PUBLIC_HEALTHZ=false removes /healthz from 8080 (overrides
# instance.json "publicHealthz"). The health check below keeps working, as
# long as OL_HEALTH_ADDR is left as it is.
# Optional: OL_MAX_CONNECTIONS=256 is the number of connections held open
# at a time on 8080 (overrides instance.json "maxConnections"); the default
# suits a container with 300 MiB of memory.
# Optional: OL_MAX_CONNECTIONS_PER_CLIENT=16 is the number of connections one
# public client address may hold while 8080 is crowded; further ones get a
# 503 at once (overrides instance.json "maxConnectionsPerClient"). Private
# and loopback addresses are exempt; set 0 behind Cloudflare, another CDN
# or a proxy with a public address.
# Optional: the limits of the site's listener are OL_HEADER_TIMEOUT=10s,
# OL_BODY_TIMEOUT=10s, OL_IDLE_TIMEOUT=3m, OL_STALL_TIMEOUT=30s,
# OL_CROWDED_STALL_TIMEOUT=5s, OL_MIN_RATE_GRACE=1m, OL_MIN_RATE=8192 (bytes
# per second) and OL_MAX_HEADER_BYTES=65536 (each overrides the matching
# instance.json field, see the docs). OL_LOG_CLIENT_IP=full|truncated|off
# says how client addresses appear in the log (default truncated).
# Optional: OL_SHUTDOWN_DELAY=10s (at most 1m, default 0) keeps the site
# serving after a stop signal while /healthz answers 503, for a load balancer
# (overrides instance.json "shutdownDelaySeconds"). The delay plus up to 8 s
# for open requests must fit into the stop timeout (docker stop: 10 s).
# Optional: OL_LOG_FORMAT=text|json and OL_LOG_LEVEL=debug|info|warn|error
# set the format and the lowest level of the log (default text, info).
# Optional: OL_HTTP_CACHE=false switches off the HTTP cache in
# /instance/cache/http (overrides instance.json "httpCache").
# Optional: OL_ALLOW_PRIVATE_ADDRESSES=true lets sources connect to
# loopback, private and link-local addresses (overrides instance.json
# "allowPrivateAddresses"); off by default.
# Optional: OL_MAX_EVENTS_PER_SOURCE=5000 is the number of events one source
# may contribute to a run (overrides instance.json "maxEventsPerSource").
# Optional: OL_DAYS_AHEAD=180 keeps events that many days ahead, for sources
# without "daysAhead" of their own (overrides instance.json "daysAhead"); no
# limit by default.
# Optional: OL_DEFAULT_DURATION=120 takes an event without an end time to last
# that many minutes (overrides instance.json "defaultDuration"); none by
# default. OL_SHOW_ESTIMATED_END=true shows that end on the site (overrides
# instance.json "showEstimatedEnd"). OL_DURATION_STEP (15, 0 = none) rounds
# those durations, OL_DURATION_EXTRA lengthens the ones read from a source
# (instance.json "durationStep" and "durationExtra").
# Optional SEO extras, off by default (see https://docs.openlitfass.org/?page=seo):
# OL_STATIC_PAGES=true (a page per event, month and place),
# OL_SITEMAP_GENERATOR=true (sitemap.xml, robots.txt).
# Optional: OL_EMBED=true writes <language>/embed.html, an event list that other
# websites can show in an iframe (overrides instance.json "embed"); off by
# default (see https://docs.openlitfass.org/?page=embed).
# The health check has a listener of its own, reachable only from inside the
# container: the site's port holds a bounded number of connections, and a
# check that waits behind them would report a busy site as unhealthy. It
# answers what /healthz on 8080 answers. serve listens on 127.0.0.1:8081
# unless OL_HEALTH_ADDR is set; set to nothing, the listener is off and
# the check uses the site's port, which then must keep its /healthz
# (OL_PUBLIC_HEALTHZ not false).
# The check reads variables only: it does not see the -health-addr flag, and
# with an empty OL_HEALTH_ADDR it asks port 8080 whatever OL_LISTEN_ADDR or
# -addr say. An address without a host (:8081) or on 0.0.0.0 is asked on
# 127.0.0.1.
# The start period is long because the first build can take several minutes on
# slow storage; the first successful check ends it.
# Shell form on purpose: the address is worked out from a variable.
# hadolint ignore=DL3025
HEALTHCHECK --interval=1m --timeout=5s --start-period=10m \
  CMD a="${OL_HEALTH_ADDR-127.0.0.1:8081}"; case $a in :*) a="127.0.0.1$a" ;; 0.0.0.0:*) a="127.0.0.1:${a#*:}" ;; esac; wget -qO- "http://${a:-127.0.0.1:8080}/healthz" >/dev/null || exit 1
# Unprivileged by default, so a container escape does not get root. The
# mounted instance directory must be writable by this user, or the container
# is started with --user (CI workflows pass the runner's own user).
USER 65532:65532
CMD ["serve", "/instance"]
