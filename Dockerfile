FROM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# modernc.org/sqlite murni Go, jadi tanpa CGO biner statis bisa jalan di image minimal.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/pos .

FROM alpine:3.20
RUN adduser -D -u 10001 pos && mkdir /data /backup && chown pos:pos /data /backup
USER pos
COPY --from=build /out/pos /usr/local/bin/pos
ENV DB_PATH=/data/pos.db BACKUP_DIR=/backup PORT=8080
VOLUME ["/data", "/backup"]
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s \
  CMD wget -q -O /dev/null "http://127.0.0.1:${PORT}/healthz" || exit 1
ENTRYPOINT ["pos"]
