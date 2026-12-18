# syntax=docker/dockerfile:1

# ---- web UI ----
FROM --platform=$BUILDPLATFORM node:24-alpine AS ui
WORKDIR /src/web/ui
COPY web/ui/package.json web/ui/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ui/ ./
RUN npm run build

# ---- build ----
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=ui /src/web/dist/app ./web/dist/app
ARG VERSION=dev
RUN CGO_ENABLED=0 go test ./... \
 && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/savehub ./cmd/savehub

# ---- runtime ----
FROM alpine:3.22
RUN apk add --no-cache tzdata su-exec ca-certificates \
 && mkdir -p /config /data
# NOTE: /devices is deliberately neither created nor declared as a VOLUME here.
# Docker copies an image directory's root ownership into an empty named volume
# on first mount, which would lock Syncthing out of its own device folders.
COPY --from=build /out/savehub /usr/local/bin/savehub
COPY docker/entrypoint.sh /entrypoint.sh
RUN chmod +x /entrypoint.sh

ENV PORT=8080 \
    DB_PATH=/config/savehub.db \
    DATA_DIR=/data \
    DEVICES_DIR=/devices \
    COVERS_DIR=/config/covers \
    DEBOUNCE_SECONDS=15 \
    DRY_RUN=false \
    PUID=1000 \
    PGID=1000 \
    TZ=UTC

VOLUME ["/config", "/data"]
EXPOSE 8080
HEALTHCHECK --interval=60s --timeout=10s --start-period=30s --retries=3 CMD ["savehub", "healthcheck"]
ENTRYPOINT ["/entrypoint.sh"]
CMD ["serve"]
