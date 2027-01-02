#!/usr/bin/env bash
# Scrapes a list of cities one at a time.
#   ./cities.sh usa Dentist cities/usa.txt      image leadgen:usa, business type, list of cities
#   ./cities.sh usa "Dentist,Cafe" cities/usa.txt several business types, one after another
#   ./cities.sh usa Dentist                     asks which list in cities/ to use
#   ./cities.sh status                          how much is done and how much is left
# Each line of a list is City|State; empty lines and lines starting with # are ignored.
# Run it again after a stop or restart: finished cities are skipped.
# At most MAX_LISTS=2 run at once; the others wait for their turn.
# GAP=1h adds a wait between cities; BLOCK_GAP is the wait after Google blocks us.
set -uo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

queues=.queues # one file per list and business type: a header, then what happened when
mkdir -p "$queues"

say()  { echo "$(date '+%F %H:%M') $*"; }
slug() { tr '[:upper:]' '[:lower:]' <<< "$*" | sed -E 's/[^a-z0-9]+/-/g; s/^-+|-+$//g'; }
cities_in() { tr -d '\r' < "$1" | grep -vE '^[[:space:]]*(#|$)'; }
is_finished() { grep -qxF -e "$1" -e "${1%%|*}" "$2" 2>/dev/null; } # older versions saved only the city name

# Without the locks, so a sleep left behind does not look like a running list.
pause() { ( for lock in "${locks[@]}"; do exec {lock}>&-; done; exec 9>&-; exec sleep "$1" ); }

duration() {
  if (( $1 >= 7200 )); then echo "about $(( ($1 + 1800) / 3600 )) h"
  else echo "about $(( ($1 + 59) / 60 )) min"; fi
}

status() {
  local file image category list line now average all_done=0 all_cities=0 all_leads=0 seconds=0 timed=0
  local row='%-20s %-14s %-11s %-34s %7s  %s\n' failed_names=""
  local files=("$queues"/*.queue)
  [[ -e "${files[0]}" ]] || { echo "No list has been started yet."; return; }

  # Used for a business type that has not finished a city yet.
  read -r seconds timed < <(cat "${files[@]}" | awk -F'\t' '$2=="START"{s=$1;c=$3} $2=="DONE"&&$3==c{t+=$1-s;n++} END{print t+0,n+0}')
  # shellcheck disable=SC2059
  printf "$row" "BUSINESS TYPE" LIST CITIES NOW LEADS "TIME LEFT"
  for file in "${files[@]}"; do
    IFS=$'\t' read -r image category list < "$file"
    [[ -f "$list" ]] || continue
    local finished="finished-$image-$category.txt" progress done=0 leads=0 total=0 failed=0 left="-"
    local event city searched areas saved own_seconds own_timed
    progress="$(./country.sh progress-dir "$image" "$category")"
    IFS=$'\t' read -r _ event city < <(tail -n +2 "$file" | tail -1)
    while IFS= read -r line; do
      total=$((total + 1))
      if is_finished "$line" "$finished"; then done=$((done + 1))
      elif [[ "$(awk -F'\t' -v c="$line" '$3==c{e=$2} END{print e}' "$file")" == FAILED ]]; then
        failed=$((failed + 1)); failed_names+="  $category: ${line%%|*}"$'\n'
      fi
      if read -r searched areas saved 2>/dev/null < "$progress/$(slug "${line//|/ }").txt"; then leads=$((leads + saved)); fi
    done < <(cities_in "$list")

    if (( done == total )); then now="finished"
    elif flock -n "$file" true; then now="NOT RUNNING"
    elif [[ "${event:-}" == START ]]; then
      now="${city%%|*}"
      if read -r searched areas saved 2>/dev/null < "$progress/$(slug "${city//|/ }").txt"; then now+=", area $searched of $areas"; fi
    elif [[ "${event:-}" == BLOCKED ]]; then now="paused: Google blocked us"
    elif [[ "${event:-}" == DONE || "${event:-}" == FAILED ]]; then now="between cities"
    else now="waiting for its turn"; fi

    read -r own_seconds own_timed < <(awk -F'\t' '$2=="START"{s=$1;c=$3} $2=="DONE"&&$3==c{t+=$1-s;n++} END{print t+0,n+0}' "$file")
    (( own_timed > 0 )) || { own_seconds=$seconds; own_timed=$timed; }
    if (( done < total && own_timed > 0 )); then
      average=$((own_seconds / own_timed))
      left="$(duration $((average * (total - done))))"
    fi
    (( done < total )) || left="0"
    # shellcheck disable=SC2059
    printf "$row" "$category" "$(basename "$list" .txt)" "$done of $total" "$now" "$leads" "$left"
    all_done=$((all_done + done)) all_cities=$((all_cities + total)) all_leads=$((all_leads + leads))
  done
  echo
  (( all_cities == 0 )) || echo "Total: $all_done of $all_cities cities ($((100 * all_done / all_cities))%), $all_leads leads saved on this computer"
  [[ -z "$failed_names" ]] || printf 'Failed, tried again when the list is started again:\n%s' "$failed_names"
}

if [[ "${1:-}" == status ]]; then status; exit; fi

image="${1:?image name, e.g. uk}"
IFS=',' read -ra categories <<< "${2:?business type, e.g. Dentist}"
gap="${GAP:-0}"
block_gap="${BLOCK_GAP:-12h}"
max_lists="${MAX_LISTS:-2}"
list="${3:-}"

if [[ -z "$list" ]]; then
  shopt -s nullglob
  lists=(cities/*.txt)
  (( ${#lists[@]} > 0 )) || { echo "there are no lists in cities/" >&2; exit 1; }
  if [[ ! -t 0 ]]; then
    echo "add the list to use, e.g. $0 $image $2 ${lists[0]}" >&2
    printf '  %s\n' "${lists[@]}" >&2
    exit 1
  fi
  PS3="Number of the list: "
  select list in "${lists[@]}"; do [[ -n "$list" ]] && break; done
  [[ -n "$list" ]] || exit 1
fi
[[ -f "$list" ]] || { echo "there is no file $list" >&2; exit 1; }
mapfile -t lines < <(cities_in "$list")
say "Using $list: ${#lines[@]} cities"

# The locks are released by themselves when this script and its scraper end.
declare -A queue_of
locks=()
for i in "${!categories[@]}"; do
  category="$(sed -E 's/^ +| +$//g' <<< "${categories[i]}")"
  [[ -n "$category" ]] || { unset "categories[i]"; continue; }
  categories[i]="$category"
  file="$queues/$(slug "$image $category $(basename "$list" .txt)").queue"
  exec {lock}>> "$file"
  flock -n "$lock" || { echo "$category with $list is already running; see $0 status" >&2; exit 1; }
  printf '%s\t%s\t%s\n' "$image" "$category" "$list" > "$file.new"
  tail -n +2 "$file" | grep -vP '\tWAITING\t' >> "$file.new"
  printf '%s\tWAITING\t\n' "$(date +%s)" >> "$file.new"
  cat "$file.new" > "$file" && rm "$file.new"
  queue_of[$category]="$file"
  locks+=("$lock")
done

told=""
while true; do
  for (( slot = 1; slot <= max_lists; slot++ )); do
    exec 9>> "$queues/slot-$slot.lock"
    flock -n 9 && break 2
  done
  [[ -n "$told" ]] || say "WAITING: $max_lists lists are already running"
  told=1
  pause "${SLOT_GAP:-20}"
done

run_list() {
  local category="$1" file="${queue_of[$1]}" finished="finished-$image-$1.txt" blocks=0 line city state code
  note() { printf '%s\t%s\t%s\n' "$(date +%s)" "$1" "$line" >> "$file"; }
  touch "$finished"
  for line in "${lines[@]}"; do
    IFS='|' read -r city state <<< "$line"
    is_finished "$line" "$finished" && continue
    while true; do
      say "START $city ($category)"
      note START
      ./country.sh run "$image" "$city" "$category" "$state" < /dev/null
      code=$?
      case $code in
        0)
          echo "$city|$state" >> "$finished"
          blocks=0
          note DONE
          say "DONE $city ($category)"
          pause "$gap"
          break ;;
        3)
          blocks=$((blocks + 1))
          note BLOCKED
          if (( blocks == 3 )); then
            say "STOPPED: blocked 3 times in a row at $city"
            exit 3
          fi
          say "BLOCKED at $city, trying it again in $block_gap"
          pause "$block_gap" ;;
        130|143)
          note STOPPED
          say "STOPPED by hand at $city"
          exit 0 ;;
        *)
          note FAILED
          if (( code == 137 )); then say "FAILED $city: it was killed, most likely for using too much memory"
          else say "FAILED $city"; fi
          pause "${FAIL_GAP:-60}"
          break ;;
      esac
    done
  done
  say "All cities done for $category"
}

for category in "${categories[@]}"; do run_list "$category"; done
