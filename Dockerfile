FROM golang:1.25-alpine AS build
ARG VERSION=dev
ARG COMMIT=none
ARG DATE=unknown
WORKDIR /src
RUN apk add --no-cache git ca-certificates
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build \
  -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.date=${DATE}" \
  -o /out/somanyapikeys ./cmd/server

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata \
  && adduser -D -H -u 1000 app
WORKDIR /app
COPY --from=build /out/somanyapikeys /app/somanyapikeys
RUN mkdir -p /app/data && chown -R app:app /app
USER app
ENV LISTEN=:8080 \
    DB_PATH=/app/data/gateway.db \
    UPSTREAM=https://integrate.api.nvidia.com/v1
EXPOSE 8080
VOLUME ["/app/data"]
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s \
  CMD wget -qO- http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["/app/somanyapikeys"]
