# syntax=docker/dockerfile:1

FROM oven/bun:1.4-alpine AS web-build
WORKDIR /build/web
COPY web/package.json web/bun.lock* ./
RUN --mount=type=cache,target=/root/.bun bun install --frozen-lockfile
COPY web/ ./
RUN bun run build

FROM golang:1.27-alpine AS builder
WORKDIR /build
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
COPY --from=web-build /build/internal/presentation/web/dist ./internal/presentation/web/dist

RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -ldflags="-s -w" -o /dl-go .

FROM alpine:3.24
RUN apk add --no-cache setpriv
COPY --from=builder /dl-go /app/dl-go
COPY entrypoint.sh /app/entrypoint.sh
RUN chmod +x /app/entrypoint.sh
WORKDIR /app
ENV DL_DATA_DIR=/data
ENV PUID=1000
ENV PGID=1000
ENV PORT=8080
EXPOSE 8080
VOLUME /data
ENTRYPOINT ["/app/entrypoint.sh"]
CMD ["/app/dl-go"]
