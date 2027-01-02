# One image per country: the scraper plus that country's cities and localities.
# ./country.sh build fills in the arguments; see README.md.

FROM golang:1.27.5-trixie AS build
WORKDIR /src
COPY src/go.mod src/go.sum ./
RUN go mod download
COPY src .
RUN CGO_ENABLED=0 go build -o /out/scraper . \
 && CGO_ENABLED=0 go build -o /out/playwright github.com/mxschmitt/playwright-go/cmd/playwright

FROM debian:trixie-slim AS scraper
ENV PLAYWRIGHT_BROWSERS_PATH=/opt/browsers PLAYWRIGHT_DRIVER_PATH=/opt/playwright-driver
COPY --from=build /out/playwright /usr/local/bin/playwright
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates \
 && playwright install --with-deps chromium \
 && chmod -R a+rX /opt/browsers /opt/playwright-driver \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --create-home app
COPY --from=build /out/scraper /usr/local/bin/scraper
# The browser is already installed above; do not download it at every start.
ENV SCRAPEMATE_SKIP_PLAYWRIGHT_BROWSER_INSTALL=1
USER app
CMD ["scraper"]

FROM debian:trixie-slim AS map-tools
ENV PATH=/usr/lib/postgresql/17/bin:$PATH
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl osmium-tool sqlite3 \
      postgresql-17 postgresql-17-postgis-3 \
 && rm -rf /var/lib/apt/lists/*
WORKDIR /map-service
COPY map-service/osm.sh .

# The map file stays in a build cache, so an interrupted download resumes on the next build.
FROM map-tools AS map-extract
ARG MAP_URL
ARG MAP_REFRESH=
ENV MAP_URL=$MAP_URL
RUN --mount=type=cache,id=osm-maps,target=/cache,sharing=locked \
    export OSM_DATA_DIR=/cache \
 && ./osm.sh download ${MAP_REFRESH:+--update} \
 && ./osm.sh extract --force \
 && mkdir /map \
 && mv /cache/*.geojsonseq /cache/*.tsv /cache/*-extract.version /map/ \
 && rm -f /cache/*-places.osm.pbf

FROM map-extract AS map-data
COPY map-service/sql sql
ARG COUNTRY
ARG CITY_DENSITY=
RUN export OSM_DATA_DIR=/map DB_CONTAINER=local COUNTRY="$COUNTRY" CITY_DENSITY="$CITY_DENSITY" \
 && mkdir /tmp/pg && chown postgres /tmp/pg \
 && runuser -u postgres -- initdb -D /tmp/pg >/dev/null \
 && runuser -u postgres -- pg_ctl -D /tmp/pg -w -l /tmp/pg/log start -o "-c listen_addresses='' -c fsync=off \
      -c shared_buffers=512MB -c max_wal_size=8GB -c dynamic_shared_memory_type=mmap" >/dev/null \
 && ./osm.sh import \
 && ./osm.sh verify \
 && ./osm.sh export /country.db \
 && runuser -u postgres -- pg_ctl -D /tmp/pg -m immediate stop >/dev/null \
 && rm -rf /tmp/pg

FROM scraper AS country
COPY --from=map-data /country.db /country.db
ENV COUNTRY_DATA=/country.db
