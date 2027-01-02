#!/usr/bin/env bash
# Builds and runs one scraper image per country. Run without arguments for help.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

die()  { printf 'error: %s\n' "$*" >&2; exit 1; }
slug() { tr '[:upper:]' '[:lower:]' <<< "$*" | sed -E 's/[^a-z0-9]+/-/g; s/^-+|-+$//g'; }

# The .env file may set DATA_DIR too.
data_dir() {
  local dir="${DATA_DIR:-}"
  [[ -n "$dir" || ! -f .env ]] || dir="$(set -a; . ./.env >/dev/null 2>&1; echo "${DATA_DIR:-}")"
  echo "${dir:-$HOME/Documents/data}"
}

usage() {
  cat <<TXT
Usage:
  $0 build <name> <map> <country>     build the image leadgen:<name>
      <map> is a Geofabrik region or the full URL of an .osm.pbf file
      e.g. $0 build usa north-america/us "United States"
      MAP_REFRESH=1 gets the newest map; CITY_DENSITY=<people per km2> tunes city sizes
  $0 run <name> [city] [category] [state]
      e.g. $0 run usa Austin Gym Texas    asks for whatever is left out
      The container is called leadgen-<name>-<city>-<category>; NAME=... picks another name
      DETACH=1 runs it in the background; PAGES=6 opens more pages at once (normally 3)
      Leads are saved in $(data_dir); DATA_DIR=<folder> picks another place
      MEMORY=3g is the most memory one scraper may use
  $0 list                             images, and what each container is doing
  $0 logs <container>                 follow one container
  $0 stop <container>                 save what was found, then stop
TXT
}

cmd_build() {
  [[ $# -eq 3 ]] || { usage >&2; exit 1; }
  local name url="$2"
  name="$(slug "$1")"
  [[ "$url" == *://* ]] || url="https://download.geofabrik.de/$url-latest.osm.pbf"
  docker build -t "leadgen:$name" --target country --progress plain \
    --label "leadgen.country=$3" --label "leadgen.map=$url" \
    --build-arg MAP_URL="$url" --build-arg COUNTRY="$3" --build-arg CITY_DENSITY="${CITY_DENSITY:-}" \
    --build-arg MAP_REFRESH="${MAP_REFRESH:+$(date +%F)}" ${BUILD_ARGS:-} .
  echo "Built leadgen:$name. Start it with: $0 run $name"
}

cmd_run() {
  [[ $# -ge 1 ]] || { usage >&2; exit 1; }
  local name city="${2:-}" category="${3:-}" state="${4:-}" container mode=(--rm -i)
  name="$(slug "$1")"
  docker image inspect "leadgen:$name" >/dev/null 2>&1 || die "there is no image leadgen:$name; build it first"
  local data progress=""
  data="$(data_dir)"
  mkdir -p "$data" || die "cannot create the folder $data"
  data="$(cd "$data" && pwd)"
  [[ -z "$city" || -z "$category" ]] || progress="/data/.progress/$(slug "$name $category")/$(slug "$city $state").txt"

  container="$(slug "${NAME:-leadgen $name $city $category}")"
  if [[ -n "${DETACH:-}" ]]; then
    [[ -n "$city" && -n "$category" ]] || die "give the city and category when running in the background"
    docker rm "$container" >/dev/null 2>&1 || true # a finished run; a running one is kept and reported below
    mode=(-d)
  elif [[ -t 0 ]]; then mode+=(-t); fi

  echo "Container: $container, saving in $data"
  CITY="$city" CATEGORY="$category" STATE="$state" \
    docker run "${mode[@]}" --name "$container" --label leadgen.run="$name" \
    --init --shm-size 1g --stop-timeout 120 --memory "${MEMORY:-3g}" --memory-swap "${MEMORY:-3g}" \
    --user "$(id -u):$(id -g)" -e HOME=/tmp -v "$data:/data" -e DATA_DIR=/data -e PROGRESS_FILE="$progress" \
    -e CITY -e CATEGORY -e STATE -e PAGES="${PAGES:-}" "leadgen:$name"
}

cmd_list() {
  echo "Images:"
  docker images leadgen --format '  {{.Repository}}:{{.Tag}}  {{.Size}}  built {{.CreatedSince}}'
  echo "Containers:"
  docker ps -a --filter label=leadgen.run --format '{{.Names}}|{{.Status}}' | while IFS='|' read -r container status; do
    echo "  $container  ($status)"
    docker logs "$container" 2>/dev/null < /dev/null | grep '^\[' | tail -1 | sed 's/^/      /' || true
  done
}

cmd_progress_dir() { echo "$(data_dir)/.progress/$(slug "$1 $2")"; }

command="${1:-help}"
shift || true
case "$command" in
  build|run|list) "cmd_$command" "$@" ;;
  progress-dir) cmd_progress_dir "$@" ;; # for cities.sh
  logs) docker logs -f "${1:?container name}" ;;
  stop) docker stop "${1:?container name}" ;;
  help|-h|--help) usage ;;
  *) usage >&2; die "unknown command: $command" ;;
esac
