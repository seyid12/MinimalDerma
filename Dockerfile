# syntax=docker/dockerfile:1

# --- Stage 1: Build static Go binary (multi-arch: amd64 / arm64) ---
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS builder

ARG TARGETOS=linux
ARG TARGETARCH

WORKDIR /src
RUN apk add --no-cache git ca-certificates tzdata

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/salon-api ./cmd/api

# --- Stage 2: Minimal non-root runtime image (~25 MB) ---
FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata wget \
    && addgroup -S salon && adduser -S -G salon salon

WORKDIR /app
COPY --from=builder /out/salon-api /app/salon-api

USER salon:salon
EXPOSE 8080

HEALTHCHECK --interval=15s --timeout=3s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/healthz || exit 1

ENTRYPOINT ["/app/salon-api"]
