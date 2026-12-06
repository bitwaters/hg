# syntax=docker/dockerfile:1
FROM node:22-bookworm-slim AS frontend
WORKDIR /build/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

FROM golang:1.26-bookworm AS backend
WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
COPY web/ ./web/
COPY --from=frontend /build/web/app/ ./web/app/
ARG TARGETOS=linux
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w" -o /out/hongguo .

FROM debian:bookworm-slim AS runtime
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates ffmpeg \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --gid 10001 hongguo \
    && useradd --uid 10001 --gid 10001 --home-dir /app --no-create-home --shell /usr/sbin/nologin hongguo \
    && mkdir -p /app/.cache \
    && chown -R 10001:10001 /app
WORKDIR /app
COPY --from=backend /out/hongguo /usr/local/bin/hongguo
COPY THIRD_PARTY.md /usr/share/doc/hongguo/THIRD_PARTY.md
ENV HONGGUO_LISTEN_ADDR=0.0.0.0 FFMPEG=/usr/bin/ffmpeg GOMAXPROCS=2 GOMEMLIMIT=1536MiB
USER 10001:10001
EXPOSE 17890
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 CMD ["/usr/local/bin/hongguo", "-healthcheck"]
ENTRYPOINT ["/usr/local/bin/hongguo"]
