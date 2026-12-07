# ===========================
# Stage 1 - Build
# ===========================
FROM golang:1.25 AS builder

WORKDIR /src

# Сначала зависимости (для кеширования)
COPY go.mod go.sum* ./
RUN go mod download

# Исходники
COPY . .

# Собираем статический бинарник (без CGO)
RUN CGO_ENABLED=0 \
    GOOS=linux \
    GOARCH=amd64 \
    go build \
    -ldflags="-s -w" \
    -o avito-ai-host \
    ./cmd/bot

# ===========================
# Stage 2 - Runtime
# ===========================
FROM debian:bookworm-slim

WORKDIR /app

# SSL сертификаты для HTTPS
RUN apt-get update && \
    apt-get install -y ca-certificates && \
    rm -rf /var/lib/apt/lists/*

COPY --from=builder /src/avito-ai-host .

RUN mkdir -p /app/logs /app/data

ENTRYPOINT ["/bin/sh", "-c", "ln -sfn /app/config-data/config.yaml /app/config.yaml && exec ./avito-ai-host -config /app/config.yaml"]
