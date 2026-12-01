FROM golang:1.27-alpine3.22 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -buildid=" -o /out/api ./cmd/api

FROM alpine:3.22.2
RUN apk add --no-cache ca-certificates \n    && addgroup -S app && adduser -S -G app app \n    && mkdir -p /app/cache/images \n    && chown -R app:app /app
WORKDIR /app
COPY --from=build /out/api /app/api
ENV GIN_MODE=release
USER app
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s CMD wget -q -O /dev/null "http://127.0.0.1:${APP_PORT:-8080}/health/live" || exit 1
ENTRYPOINT ["/app/api"]
