# syntax=docker/dockerfile:1

FROM golang:1.27-alpine AS builder
WORKDIR /build
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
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
