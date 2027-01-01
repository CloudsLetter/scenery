# syntax=docker/dockerfile:1
# Scenery multi-stage image: static frontend export -> Go+libvips build ->
# slim runtime. The exported frontend is embedded into the Go binary
# (apps/server/internal/webui), so the runtime stage needs no Node, no Next
# server and no entrypoint script: one process, one port.
# Build context is the repository root.

FROM node:24-bookworm-slim AS web
ENV PNPM_HOME=/pnpm PATH=/pnpm:$PATH
RUN corepack enable && corepack prepare pnpm@12.31.0 --activate
WORKDIR /src
COPY pnpm-workspace.yaml pnpm-lock.yaml ./
COPY packages/api-contract/package.json packages/api-contract/
COPY apps/web/package.json apps/web/
RUN pnpm install --frozen-lockfile --filter @scenery/web... --filter @scenery/api-contract...
COPY packages/api-contract packages/api-contract
COPY apps/web apps/web
# check-export.mjs (run by the web build) reads shell route names from
# webui.go, so the file must exist in the build context before building.
COPY apps/server/internal/webui/webui.go apps/server/internal/webui/webui.go
# output: "export" -> apps/web/out (HTML/CSS/JS only; no server runtime).
RUN pnpm --filter @scenery/web build

FROM golang:1.27-bookworm AS server
RUN apt-get update && apt-get install -y --no-install-recommends pkg-config libvips-dev && rm -rf /var/lib/apt/lists/*
WORKDIR /src
COPY apps/server/go.mod apps/server/go.sum apps/server/
COPY apps/server ./apps/server
# Embed the exported frontend; internal/webui serves it as its NotFound route.
COPY --from=web /src/apps/web/out apps/server/internal/webui/static/
RUN cd apps/server && CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o /out/scenery ./cmd/scenery

FROM debian:bookworm-slim AS runtime
RUN apt-get update && apt-get install -y --no-install-recommends libvips42 ca-certificates tzdata && rm -rf /var/lib/apt/lists/* \
  && useradd --system --uid 10001 --home-dir /data --shell /usr/sbin/nologin scenery \
  && mkdir -p /data && chown scenery:scenery /data
COPY --from=server /out/scenery /usr/local/bin/scenery
USER scenery
ENV SCENERY_ADDR=:8080 \
    SCENERY_DATA_DIR=/data \
    SCENERY_PUBLIC_URL=http://localhost:8080
VOLUME ["/data"]
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/scenery"]
