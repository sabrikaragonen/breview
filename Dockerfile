# breview in hosted mode. See docs/hosting.md.

FROM node:22-bookworm-slim AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.23-bookworm AS build
WORKDIR /src
COPY . .
COPY --from=web /src/web/dist ./web/dist
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w -X github.com/sabrikaragonen/breview/internal/version.Version=${VERSION}" \
    -o /out/breview .

FROM debian:bookworm-slim
RUN set -eux; \
    apt-get update; \
    apt-get install -y --no-install-recommends ca-certificates curl git; \
    curl -fsSL https://cli.github.com/packages/githubcli-archive-keyring.gpg -o /usr/share/keyrings/githubcli.gpg; \
    echo "deb [arch=$(dpkg --print-architecture) signed-by=/usr/share/keyrings/githubcli.gpg] https://cli.github.com/packages stable main" > /etc/apt/sources.list.d/githubcli.list; \
    apt-get update; \
    apt-get install -y --no-install-recommends gh; \
    curl -LsSf https://getbruin.com/install/cli | sh -s -- -b /usr/local/bin; \
    rm -rf /var/lib/apt/lists/*; \
    useradd --create-home --uid 10001 breview; \
    install -d -o breview -g breview /data /data/cache /data/config
COPY --from=build /out/breview /usr/local/bin/breview
USER breview
# bruin downloads its SQL parser on first use: do that now, so that the first
# review does not wait for it (and does not need network access for it).
RUN set -eux; \
    mkdir -p /tmp/warm/p/assets; cd /tmp/warm; git init -q .; \
    printf 'name: warm\n' > p/pipeline.yml; \
    printf '/* @bruin\nname: a.b\ntype: duckdb.sql\n@bruin */\nselect 1 as x\n' > p/assets/b.sql; \
    TELEMETRY_OPTOUT=1 bruin internal parse-pipeline --column-lineage p > out.json; \
    grep -q '"a.b"' out.json; \
    rm -rf /tmp/warm
ENV BREVIEW_HOSTED=1 \
    BREVIEW_CACHE_DIR=/data/cache \
    BREVIEW_CONFIG_DIR=/data/config \
    PORT=7878
VOLUME ["/data"]
EXPOSE 7878
# BREVIEW_PUBLIC_URL (or --public-url) is required: the URL users open.
ENTRYPOINT ["breview"]
CMD ["--host", "0.0.0.0"]
