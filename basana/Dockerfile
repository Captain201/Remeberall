# Stage 1: build one static binary (Go stdlib only, SQLite linked statically).
FROM golang:1.24-alpine AS build
RUN apk add --no-cache gcc musl-dev sqlite-dev sqlite-static
WORKDIR /src
COPY . .
# GIT_SHA is the standards baseline name; GIT_COMMIT is what _build-docker.ps1 passes.
ARG GIT_SHA=""
ARG GIT_COMMIT=""
ARG BUILD_TIME=""
RUN SHA="${GIT_SHA:-${GIT_COMMIT:-unknown}}" && \
    CGO_ENABLED=1 go build -trimpath \
      -ldflags "-s -w -linkmode external -extldflags '-static' -X main.commit=${SHA} -X main.built=${BUILD_TIME}" \
      -o /basana .

# Stage 2: nothing but the binary and CA certificates (for Google and Captain's Tools over HTTPS).
# The binary starts as root only to chown /data, then drops to UID 10001 before opening anything.
FROM scratch
COPY --from=build /basana /basana
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
ENV DATA_DIR=/data PORT=8880 TZ=Australia/Brisbane
VOLUME /data
EXPOSE 8880
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s CMD ["/basana","healthcheck"]
ENTRYPOINT ["/basana"]
