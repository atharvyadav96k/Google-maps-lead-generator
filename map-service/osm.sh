#!/usr/bin/env bash
# Offline OpenStreetMap pipeline: Geofabrik -> osmium -> PostgreSQL/PostGIS -> Go API.
# Every command is safe to run repeatedly. Run without arguments for help.
#
# Map data (c) OpenStreetMap contributors, ODbL 1.0 - https://www.openstreetmap.org/copyright
set -euo pipefail

SERVICE_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
DATA_DIR="${OSM_DATA_DIR:-$SERVICE_DIR/../data/osm}"

# Any Geofabrik extract works, e.g. OSM_REGION=asia/india/western-zone for a smaller one.
REGION="${OSM_REGION:-asia/india}"
# MAP_URL is the full address of any other .osm.pbf file and replaces OSM_REGION.
LATEST_URL="${MAP_URL:-https://download.geofabrik.de/$REGION-latest.osm.pbf}"
NAME="$(basename "$LATEST_URL" .osm.pbf)"
NAME="${NAME%-latest}"

PBF="$DATA_DIR/$NAME-latest.osm.pbf"
VERSION_FILE="$DATA_DIR/$NAME-latest.version"       # which dated Geofabrik file $PBF is
EXTRACT_PBF="$DATA_DIR/$NAME-places.osm.pbf"        # places + admin boundaries only
EXTRACT_JSON="$DATA_DIR/$NAME-places.geojsonseq"    # same, one GeoJSON feature per line
MEMBERS_TSV="$DATA_DIR/$NAME-boundary-members.tsv"  # label/admin_centre/subarea links
EXTRACT_VERSION="$DATA_DIR/$NAME-extract.version"   # which map file the extract came from

PLACE_TYPES="city,town,village,suburb,neighbourhood,quarter,locality,hamlet"

# People per km2, used to judge how big a city should be when its boundary is unclear.
case "$NAME" in india|*-zone) CITY_DENSITY="${CITY_DENSITY:-10000}" ;; *) CITY_DENSITY="${CITY_DENSITY:-2000}" ;; esac

# "local" means a PostgreSQL server on this machine instead of a container.
DB_CONTAINER="${DB_CONTAINER:-leadgen-postgres}"
API_ADDR="${API_ADDR:-127.0.0.1:8080}"

log()  { printf '\033[1;34m[%s]\033[0m %s\n' "$(date +%H:%M:%S)" "$*"; }
die()  { printf '\033[1;31merror:\033[0m %s\n' "$*" >&2; exit 1; }
need() { command -v "$1" >/dev/null || die "'$1' is not installed. ${2:-}"; }
size() { du -hL "$1" | cut -f1; }

# ---------------------------------------------------------------- download --

# "latest" redirects to a dated file. Resuming against the dated URL means a
# half-finished download is never glued to a newer day's data.
remote_url() {
  local url
  url="$(curl -fsSIL --retry 3 -o /dev/null -w '%{url_effective}' "$LATEST_URL")" \
    || die "cannot reach $LATEST_URL (check your internet connection)"
  echo "$url"
}

cmd_download() {
  need curl
  mkdir -p "$DATA_DIR"
  if [[ -s "$PBF" && "${1:-}" != "--update" ]]; then
    log "map file already present: $PBF ($(size "$PBF")), skipping download"
    log "use '$0 download --update' to fetch a newer one"
    return
  fi

  local part="$PBF.part" url md5
  if [[ -s "$part" && -s "$part.url" ]]; then
    url="$(cat "$part.url")"
    if curl -fsSI -o /dev/null "$url"; then
      log "resuming interrupted download at $(size "$part")"
    else
      log "partial download is of a file Geofabrik no longer has, starting over"
      rm -f "$part" "$part.url"
      url="$(remote_url)"
    fi
  else
    rm -f "$part"
    url="$(remote_url)"
  fi

  if [[ -s "$PBF" && "$(cat "$VERSION_FILE" 2>/dev/null)" == "$(basename "$url")" ]]; then
    log "already up to date ($(basename "$url"))"
    return
  fi

  echo "$url" > "$part.url"
  log "downloading $url"
  local total have tries=0
  total="$(curl -fsSI --retry 3 "$url" | tr -d '\r' | awk 'tolower($1)=="content-length:"{print $2}')"
  [[ "$total" =~ ^[0-9]+$ ]] || die "could not read the file size from $url"
  while have="$(stat -c %s "$part" 2>/dev/null || echo 0)"; (( have < total )); do
    curl -fL --connect-timeout 20 --speed-limit 10240 --speed-time 20 -C - -o "$part" "$url" && continue
    if (( $(stat -c %s "$part" 2>/dev/null || echo 0) > have )); then tries=0; else tries=$((tries + 1)); fi
    (( tries < 5 )) || die "download keeps failing; run the same command again to resume"
    log "connection dropped, resuming"
    sleep 3
  done

  log "verifying checksum"
  if ! md5="$(curl -fsSL --retry 3 "$url.md5" | cut -d' ' -f1)"; then
    [[ "$url" != *geofabrik.de/* ]] || die "could not fetch $url.md5; run again"
    log "no checksum published for this file, checking only that it is readable"
    osmium fileinfo "$part" -F pbf >/dev/null || die "$url is not a readable .osm.pbf file"
  elif ! echo "$md5  $part" | md5sum -c --quiet -; then
    rm -f "$part" "$part.url"
    die "checksum mismatch, corrupt download removed; run again"
  fi
  mv "$part" "$PBF"
  basename "$url" > "$VERSION_FILE"
  rm -f "$part.url"
  log "map file ready: $PBF ($(size "$PBF"))"
}


map_version() { cat "$VERSION_FILE" 2>/dev/null || stat -c '%s-%Y' "$PBF"; }

cmd_extract() {
  need osmium "Install it with: sudo apt-get install -y osmium-tool"
  [[ -s "$PBF" ]] || die "no map file at $PBF; run: $0 download"

  if [[ "${1:-}" != "--force" && -s "$EXTRACT_JSON" && -s "$MEMBERS_TSV" \
        && "$(cat "$EXTRACT_VERSION" 2>/dev/null)" == "$(map_version)" ]]; then
    log "extract already matches the map file, skipping (use --force to redo)"
    return
  fi
  rm -f "$EXTRACT_VERSION"

  log "filtering places and administrative boundaries from $(basename "$PBF")"
  osmium tags-filter --overwrite -o "$EXTRACT_PBF" "$PBF" \
    "nwr/place=$PLACE_TYPES" "wr/boundary=administrative,local_authority"

  log "converting to GeoJSON and reading boundary relation members"
  osmium export --overwrite -f geojsonseq -x print_record_separator=false \
    -a type,id --geometry-types=point,polygon -o "$EXTRACT_JSON" "$EXTRACT_PBF" &
  local export_pid=$!

  osmium tags-filter -R -f opl "$EXTRACT_PBF" r/boundary=administrative,local_authority \
    | awk -v OFS='\t' '
        { for (i = 2; i <= NF; i++) if (substr($i, 1, 1) == "M") {
            n = split(substr($i, 2), m, ",")
            for (j = 1; j <= n; j++) {
              split(m[j], p, "@")
              if (p[2] == "label" || p[2] == "admin_centre" || p[2] == "subarea")
                print substr($1, 2), p[2], substr(p[1], 1, 1), substr(p[1], 2)
            } } }' > "$MEMBERS_TSV"
  wait "$export_pid" || die "osmium export failed"

  map_version > "$EXTRACT_VERSION"
  log "extracted $(wc -l < "$EXTRACT_JSON") features ($(size "$EXTRACT_JSON")) to $EXTRACT_JSON"
}

need_db() {
  if [[ "$DB_CONTAINER" == local ]]; then
    need psql
    DB_USER="${DB_USER:-postgres}" DB_NAME="${DB_NAME:-postgres}"
    return
  fi
  need docker
  [[ "$(docker inspect -f '{{.State.Running}}' "$DB_CONTAINER" 2>/dev/null)" == "true" ]] \
    || die "container '$DB_CONTAINER' is not running; start it with: docker start $DB_CONTAINER"
  DB_USER="${DB_USER:-$(docker exec "$DB_CONTAINER" printenv POSTGRES_USER || echo postgres)}"
  DB_NAME="${DB_NAME:-$(docker exec "$DB_CONTAINER" printenv POSTGRES_DB || echo "$DB_USER")}"
}

db() {
  local run=(docker exec -i "$DB_CONTAINER")
  [[ "$DB_CONTAINER" != local ]] || run=()
  "${run[@]}" psql -X -q -v ON_ERROR_STOP=1 -U "$DB_USER" -d "$DB_NAME" "$@"
}

imported_version() {
  db -At -v source="$NAME" <<< "SELECT version FROM osm.imports WHERE source = :'source' ORDER BY id DESC LIMIT 1"
}

cmd_import() {
  need_db
  [[ -s "$EXTRACT_JSON" && -s "$EXTRACT_VERSION" ]] || die "nothing extracted yet; run: $0 extract"
  local version
  version="$(cat "$EXTRACT_VERSION")"

  log "preparing the osm schema in database '$DB_NAME'"
  db < <(echo 'SET client_min_messages = warning;'; cat "$SERVICE_DIR/sql/schema.sql")

  if [[ "${1:-}" != "--force" && "$(imported_version)" == "$version" ]]; then
    log "$version is already imported, skipping (use --force to redo)"
    return
  fi

  log "loading $(size "$EXTRACT_JSON") of GeoJSON"
  db <<< 'TRUNCATE osm.staging_features, osm.staging_members'
  db -c "\\copy osm.staging_features FROM STDIN WITH (FORMAT csv, QUOTE e'\\x01', DELIMITER e'\\x02')" < "$EXTRACT_JSON"
  db -c "\\copy osm.staging_members FROM STDIN" < "$MEMBERS_TSV"

  log "building locations, boundaries and relationships"
  db -v source="$NAME" -v version="$version" -v density="$CITY_DENSITY" < "$SERVICE_DIR/sql/transform.sql" \
    || die "import failed; the previously imported data is unchanged"
  db <<< 'TRUNCATE osm.staging_features, osm.staging_members'
  log "import finished"
  cmd_count
}

cmd_seed() {
  need_db; need xz
  local out="$SERVICE_DIR/sql/seed.sql.xz"
  log "writing the data the API needs to $out"
  docker exec "$DB_CONTAINER" pg_dump -U "$DB_USER" -d "$DB_NAME" -n osm --no-owner --no-acl \
    --exclude-table-data='osm.boundaries' --exclude-table-data='osm.boundary_members' \
    --exclude-table-data='osm.imports' --exclude-table-data='osm.staging_*' \
    | xz -T0 -6 > "$out.part"
  mv "$out.part" "$out"
  log "done ($(size "$out"))"
}

# One SQLite file with everything the scraper needs, so its image needs no PostgreSQL.
cmd_export() {
  need_db; need sqlite3 "Install it with: sudo apt-get install -y sqlite3"
  [[ -n "${COUNTRY:-}" ]] || die "set COUNTRY to the name used in searches, e.g. COUNTRY='United States'"
  local out="${1:-$DATA_DIR/$NAME.db}" tmp
  tmp="$(mktemp -d)"
  db -v density="$CITY_DENSITY" < <(cat "$SERVICE_DIR/sql/export.sql"
    echo "\\copy (SELECT * FROM export_city ORDER BY id) TO STDOUT WITH (FORMAT csv)") > "$tmp/cities.csv"
  db -v density="$CITY_DENSITY" < <(cat "$SERVICE_DIR/sql/export.sql"
    echo "\\copy (SELECT * FROM export_area ORDER BY city_id, position) TO STDOUT WITH (FORMAT csv)") > "$tmp/areas.csv"
  rm -f "$out"
  sqlite3 -bail "$out" <<SQL
CREATE TABLE cities (id INTEGER PRIMARY KEY, name TEXT, names TEXT, state TEXT, state_names TEXT,
                     place_rank INTEGER, population INTEGER, latitude REAL, longitude REAL);
CREATE TABLE areas (city_id INTEGER, position INTEGER, name TEXT, latitude REAL, longitude REAL, zoom INTEGER,
                    PRIMARY KEY (city_id, position)) WITHOUT ROWID;
CREATE TABLE info (key TEXT PRIMARY KEY, value TEXT);
.mode csv
.import $tmp/cities.csv cities
.import $tmp/areas.csv areas
INSERT INTO info VALUES ('country', '${COUNTRY//\'/\'\'}'), ('map_version', '$(imported_version)'),
  ('attribution', '(c) OpenStreetMap contributors, ODbL 1.0, https://www.openstreetmap.org/copyright');
SQL
  rm -rf "$tmp"
  [[ "$(sqlite3 "$out" 'SELECT count(*) FROM cities')" -gt 0 ]] || die "no cities found in this map"
  local stateless
  stateless="$(sqlite3 "$out" "SELECT count(*) FROM cities WHERE state = ''")"
  (( stateless == 0 )) || log "note: the state of $stateless cities is unknown"
  log "exported $(sqlite3 "$out" "SELECT (SELECT count(*) FROM cities) || ' cities and ' || (SELECT count(*) FROM areas) || ' search areas'") to $out ($(size "$out"))"
}

cmd_status() {
  if [[ -s "$PBF" ]]; then echo "map file:  $PBF ($(size "$PBF"), $(map_version))"
  else echo "map file:  missing (run: $0 download)"; fi
  if [[ -s "$PBF.part" ]]; then echo "partial:   $(size "$PBF.part") downloaded (run: $0 download to resume)"; fi
  if [[ -s "$EXTRACT_JSON" ]]; then
    echo "extract:   $EXTRACT_JSON ($(size "$EXTRACT_JSON"), $(wc -l < "$EXTRACT_JSON") features)"
  else echo "extract:   missing (run: $0 extract)"; fi
  need_db
  if [[ "$(db -At <<< "SELECT to_regclass('osm.imports') IS NOT NULL")" != t ]]; then
    echo "database:  nothing imported (run: $0 import)"; return
  fi
  echo "database:  $DB_NAME, last imports:"
  db <<< "SELECT source, version, locations, boundaries, imported_at::timestamp(0)
          FROM osm.imports ORDER BY id DESC LIMIT 3"
}

cmd_count() {
  need_db
  db <<< "SELECT place_type, count(*) AS locations, count(*) FILTER (WHERE canonical_id IS NOT NULL) AS duplicates
          FROM osm.locations GROUP BY 1 ORDER BY osm.place_rank(place_type)"
}

cmd_search() {
  [[ -n "${1:-}" ]] || die "usage: $0 search <name>"
  need_db
  db -v q="$1" <<< "
    SELECT l.id, l.name, l.place_type AS type, p.name AS parent, round(l.latitude::numeric, 5) AS lat,
           round(l.longitude::numeric, 5) AS lon, l.osm_type || '/' || l.osm_id AS osm
    FROM osm.locations l LEFT JOIN osm.locations p ON p.id = l.parent_id
    WHERE l.canonical_id IS NULL AND l.search_text LIKE '%' || osm.norm(:'q') || '%'
    ORDER BY l.search_text NOT LIKE '%|' || osm.norm(:'q') || '|%', osm.place_rank(l.place_type), l.name
    LIMIT 50"
}

cmd_list() {
  [[ -n "${1:-}" ]] || die "usage: $0 list <type> [city]"
  need_db
  db -v type="$1" -v city="${2:-}" <<< "
    SELECT l.id, l.name, p.name AS parent, round(l.latitude::numeric, 5) AS lat,
           round(l.longitude::numeric, 5) AS lon
    FROM osm.locations l LEFT JOIN osm.locations p ON p.id = l.parent_id
    WHERE l.canonical_id IS NULL AND l.place_type = :'type'
      AND (:'city' = '' OR l.id IN (
            SELECT locality_id FROM osm.city_localities WHERE city_id = (
              SELECT id FROM osm.locations c
              WHERE c.canonical_id IS NULL AND c.place_type IN ('city', 'town')
                AND c.search_text LIKE '%|' || osm.norm(:'city') || '|%'
              ORDER BY osm.place_rank(c.place_type), c.population DESC NULLS LAST,
                       c.boundary_id IS NULL, c.id LIMIT 1)))
    ORDER BY l.name"
}

cmd_verify() {
  need_db
  log "checking imported data (every row should say ok)"
  local result
  result="$(db -P pager=off < "$SERVICE_DIR/sql/verify.sql")"
  echo "$result"
  if grep -q FAIL <<< "$result"; then die "some checks failed"; fi
}


cmd_api() {
  need go "See https://go.dev/doc/install"
  if [[ -z "${DATABASE_URL:-}" ]]; then
    need_db
    local published
    published="$(docker port "$DB_CONTAINER" 5432/tcp | head -1)"
    export PGHOST=127.0.0.1 PGPORT="${published##*:}" PGUSER="$DB_USER" PGDATABASE="$DB_NAME"
    PGPASSWORD="$(docker exec "$DB_CONTAINER" printenv POSTGRES_PASSWORD)"
    export PGPASSWORD
  fi
  cd "$SERVICE_DIR"
  go build -o "$SERVICE_DIR/bin/map-service" .
  API_ADDR="$API_ADDR" exec "$SERVICE_DIR/bin/map-service"
}

expect() {
  local body status
  body="$(curl -sS --max-time 15 -w '\n%{http_code}' "http://$API_ADDR/api/locations/$2")" \
    || die "the API is not answering on $API_ADDR; start it with: $0 api"
  status="${body##*$'\n'}"
  body="${body%$'\n'*}"
  if [[ "$status" == "$3" ]] && jq -e "$4" <<< "$body" >/dev/null; then
    echo "ok    $1"
  else
    echo "FAIL  $1 (HTTP $status): ${body:0:300}"
    FAILED=1
  fi
}

cmd_test_api() {
  need curl; need jq "Install it with: sudo apt-get install -y jq"
  FAILED=0
  expect "search finds Kothrud"        "search?q=Kothrud" 200 '.locations[0].name == "Kothrud"'
  expect "search ignores case"         "search?q=kothRUD" 200 '.locations[0].name == "Kothrud"'
  expect "search treats % literally"   "search?q=%25%25"  200 '.total == 0'
  expect "search needs a term"         "search"           400 '.error'
  expect "discover returns Pune"       "discover?city=Pune&limit=1000" 200 '.city.name == "Pune" and .total > 50'
  expect "Pune includes Kothrud"       "discover?city=Pune&limit=1000" 200 'any(.locations[]; .name == "Kothrud")'
  expect "Pune results are unique"     "discover?city=Pune&limit=1000" 200 '.locations | length == (unique_by(.osm_type, .osm_id) | length)'
  expect "results carry coords and ids" "discover?city=Pune&limit=1000" 200 'all(.locations[]; .latitude and .longitude and .osm_id and .osm_type)'
  expect "type filter works"           "discover?city=Pune&type=suburb" 200 '.total > 0 and all(.locations[]; .place_type == "suburb")'
  expect "limit is respected"          "discover?city=Pune&limit=5&offset=5" 200 '(.locations | length) == 5 and .offset == 5'
  expect "unknown city is a 404"       "discover?city=Nosuchcity" 404 '.error'
  expect "the larger namesake wins"    "discover?city=Aurangabad&limit=1" 200 '.city.name == "Chhatrapati Sambhajinagar" and (.other_matches | length) > 0'
  expect "bad limit is a 400"          "discover?city=Pune&limit=0" 400 '.error'
  local pune
  pune="$(curl -sS "http://$API_ADDR/api/locations/discover?city=Pune&limit=1" | jq -r '.city.id // 0')"
  expect "children of Pune"            "children?parent_id=$pune" 200 '.total > 0 and .parent.name == "Pune"'
  local kothrud
  kothrud="$(curl -sS "http://$API_ADDR/api/locations/search?q=Kothrud" | jq -r '.locations[0].id // 0')"
  expect "city_id must be a city"      "discover?city_id=$kothrud" 404 '.error'
  expect "unknown parent is a 404"     "children?parent_id=999999999999" 404 '.error'
  expect "bad parent_id is a 400"      "children?parent_id=abc" 400 '.error'
  (( FAILED == 0 )) || die "some API checks failed"
  log "all API checks passed"
}

usage() {
  cat <<TXT
Usage: $0 <command>

Pipeline (each step is skipped when already done)
  all                    download, extract and import
  download [--update]    fetch the map file; --update gets a newer one if there is one
  extract [--force]      pull places and boundaries out of the map file
  import [--force]       load the extract into PostgreSQL
  export [file]          write the SQLite file the scraper image uses; needs COUNTRY
  update                 download --update, then extract and import
  seed                   save the imported data to sql/seed.sql.xz, which new machines start from

Look things up
  status                 map file, extract and database state
  count                  locations by type
  search <name>          find a locality by name
  list <type> [city]     e.g. list suburb Pune
  suburbs [city]         same as list suburb
  neighbourhoods [city]  same as list neighbourhood

Check and serve
  verify                 sanity-check the imported data
  api                    run the HTTP API on $API_ADDR
  test-api               call every endpoint of the running API

Settings (environment): MAP_URL=$LATEST_URL CITY_DENSITY=$CITY_DENSITY DB_CONTAINER=$DB_CONTAINER API_ADDR=$API_ADDR
Map data (c) OpenStreetMap contributors, ODbL 1.0
TXT
}

command="${1:-help}"
shift || true
case "$command" in
  all)            cmd_download; cmd_extract; cmd_import ;;
  update)         cmd_download --update; cmd_extract; cmd_import ;;
  download|extract|import|seed|export|status|count|search|list|verify|api) "cmd_$command" "$@" ;;
  suburbs)        cmd_list suburb "$@" ;;
  neighbourhoods) cmd_list neighbourhood "$@" ;;
  test-api)       cmd_test_api ;;
  help|-h|--help) usage ;;
  *)              usage >&2; die "unknown command: $command" ;;
esac
