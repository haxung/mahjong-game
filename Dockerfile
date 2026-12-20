FROM node:22.14.0-bookworm AS web-build
WORKDIR /src
COPY Makefile ./
COPY web/package.json web/package-lock.json ./web/
RUN make web-deps
COPY web ./web
ARG VITE_SOURCE_URL
RUN make web-build

FROM golang:1.26.10-bookworm AS build
WORKDIR /src
ENV GOWORK=off
COPY go.mod go.sum ./
RUN go env set GOPROXY "https://proxy.golang.org,direct"
RUN go mod download
COPY Makefile ./
COPY cmd ./cmd
COPY internal ./internal
COPY pkg ./pkg
COPY rules ./rules
COPY LICENSE ./LICENSE
COPY licenses ./licenses
RUN CGO_ENABLED=0 make build

FROM debian:bookworm-slim
LABEL org.opencontainers.image.version="v1.0.0"
LABEL org.opencontainers.image.licenses="AGPL-3.0-only"
RUN apt-get update && apt-get install -y --no-install-recommends nginx ca-certificates util-linux \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --gid 1000 mahjong && useradd --uid 1000 --gid 1000 --no-create-home mahjong \
    && mkdir -p /app/data /app/logs && chown -R 1000:1000 /app

WORKDIR /app

COPY --from=build /src/bin/mahjong-server /usr/local/bin/mahjong-server
COPY --from=build /src/bin/licenses /usr/local/share/mahjong-server/licenses
COPY --from=web-build /src/web/dist /app/web
COPY deploy/nginx-main.conf /app/nginx.conf
COPY deploy/nginx.conf /app/nginx-server.conf
COPY --chmod=755 deploy/entrypoint.sh /usr/local/bin/mahjong-entrypoint
COPY config.example.toml /app/config.toml
USER 1000:1000
EXPOSE 8081
ENTRYPOINT ["mahjong-entrypoint"]
CMD ["-config", "/app/config.toml"]
