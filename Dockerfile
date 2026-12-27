FROM golang:1.27-bookworm AS builder

ENV GO111MODULE=on

WORKDIR /build

# hadolint ignore=DL3015
RUN apt-get update && \
    apt-get install -y \
        unzip \
        curl \
        zlib1g-dev && \
    rm -rf /var/lib/apt/lists/*

COPY go.mod go.sum ./
RUN go mod tidy

RUN go run github.com/AshokShau/gotdbot/scripts/tools@v0.10.1

COPY install.sh ./
COPY . .

RUN mkdir -p /build/config/cookies && \
    chmod +x install.sh && \
    ./install.sh -n --quiet --skip-summary && \
    GO111MODULE=on go list ./internal/database && \
    CGO_ENABLED=1 GO111MODULE=on go build -v -trimpath -ldflags="-w -s" -o app ./cmd/app/


FROM debian:bookworm-slim

RUN apt-get update && \
    apt-get install -y --no-install-recommends \
        ffmpeg \
        curl \
        unzip && \
    rm -rf /var/lib/apt/lists/*

COPY --from=builder /etc/ssl/certs /etc/ssl/certs

RUN curl -fL \
      https://github.com/yt-dlp/yt-dlp/releases/latest/download/yt-dlp_linux \
      -o /usr/local/bin/yt-dlp && \
    chmod 0755 /usr/local/bin/yt-dlp && \
    curl -fsSL https://deno.land/install.sh -o /tmp/deno-install.sh && \
    DENO_INSTALL=/usr/local sh /tmp/deno-install.sh && \
    rm -f /tmp/deno-install.sh

ENV DENO_INSTALL=/usr/local
ENV PATH=$DENO_INSTALL/bin:$PATH

RUN useradd -r -u 10001 -m -d /home/appuser appuser && \
    mkdir -p /app /home/appuser/.cache/deno && \
    chown -R appuser:appuser /app /home/appuser

WORKDIR /app

ENV HOME=/home/appuser
ENV DENO_DIR=/home/appuser/.cache/deno

COPY --from=builder /build/app /app/app
COPY --from=builder /build/config/cookies /app/config/cookies
COPY --from=builder /build/libtdjson.so* /app/
RUN chown -R appuser:appuser /app

ENV LD_LIBRARY_PATH=/app

EXPOSE 10000

USER appuser
ENTRYPOINT ["/app/app"]