# syntax=docker/dockerfile:1

# Stage 1: Build React SPA Frontend
FROM node:25-alpine AS frontend-builder
WORKDIR /src/frontend
COPY frontend/package*.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

# Stage 2: Build Single-Binary Hub (embedded UI + CGO SQLite) & Static Agent
FROM golang:1.25-bookworm AS go-builder
ARG VERSION=1.0.0
RUN apt-get update && apt-get install -y --no-install-recommends gcc libc6-dev && rm -rf /var/lib/apt/lists/*
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
COPY --from=frontend-builder /src/frontend/dist/ ./internal/webui/dist/
RUN CGO_ENABLED=1 go build -ldflags="-s -w -X main.version=${VERSION}" -o /out/oci-noc-hub ./cmd/hub
RUN CGO_ENABLED=0 go build -ldflags="-s -w -X main.version=${VERSION}" -o /out/oci-noc-agent ./cmd/agent

# Stage 3: Minimal Production Runtime Image
FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates tzdata && rm -rf /var/lib/apt/lists/*
COPY --from=go-builder /out/oci-noc-hub /usr/local/bin/oci-noc-hub
COPY --from=go-builder /out/oci-noc-agent /usr/local/bin/oci-noc-agent
RUN mkdir -p /var/lib/oci-monitor-anything
WORKDIR /var/lib/oci-monitor-anything
EXPOSE 9105
VOLUME ["/var/lib/oci-monitor-anything"]
ENTRYPOINT ["/usr/local/bin/oci-noc-hub"]
