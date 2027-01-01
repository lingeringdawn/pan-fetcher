# Stage 1: Build
FROM golang:1.26-alpine AS builder

RUN apk add --no-cache gcc musl-dev sqlite-dev

WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=1 go build -ldflags="-s -w" -o pan-fetcher .

# Stage 2: Runtime
FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata sqlite-libs curl su-exec \
    && addgroup -g 1000 -S app \
    && adduser -u 1000 -G app -S -D app

ENV TZ=Asia/Shanghai
# Only relevant when Jackett is installed from the web UI rather than run as a
# separate service: Alpine is musl-based, so the glibc build would not run here.
# docker-compose.yml supplies Jackett as its own service, which makes this moot.
ENV JACKETT_MUSL=1

WORKDIR /app
COPY --from=builder /build/pan-fetcher .
COPY --from=builder /build/scripts/docker-entrypoint.sh /usr/local/bin/docker-entrypoint.sh

# Default config — override via volume mount for production. The container
# listens on all interfaces; publish the port to loopback only (compose does)
# unless the panel must be reachable from the LAN.
RUN printf '[server]\nport = 8115\ndomain = "0.0.0.0"\n' > /app/config.toml \
    && chmod +x /usr/local/bin/docker-entrypoint.sh \
    && mkdir -p /app/data \
    && chown -R app:app /app

VOLUME ["/app/data"]
EXPOSE 8115

HEALTHCHECK --interval=30s --timeout=5s --retries=3 \
  CMD curl -fs http://localhost:8115/ || exit 1

# The entrypoint drops privileges to the app user before exec'ing the server.
ENTRYPOINT ["/usr/local/bin/docker-entrypoint.sh", "./pan-fetcher", "server", "--port", "8115", "--domain", "0.0.0.0"]
