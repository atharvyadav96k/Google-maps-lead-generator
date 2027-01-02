#!/usr/bin/env bash
# Scrapes a list of cities one at a time, with a long gap between them.
#   ./cities.sh uk Dentist cities/uk.txt     image leadgen:uk, business type, list of cities
#   ./cities.sh uk Dentist                   asks which list in cities/ to use
# Each line of a list is City|State; empty lines and lines starting with # are ignored.
# Run it again after a stop or restart: finished cities are skipped.
# GAP is the time between cities, BLOCK_GAP the wait after Google blocks us.
set -uo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

image="${1:?image name, e.g. uk}"
category="${2:?business type, e.g. Dentist}"
gap="${GAP:-3h}"
block_gap="${BLOCK_GAP:-12h}"
list="${3:-}"
finished="finished-$image-$category.txt"

say() { echo "$(date '+%F %H:%M') $*"; }

if [[ -z "$list" ]]; then
  shopt -s nullglob
  lists=(cities/*.txt)
  (( ${#lists[@]} > 0 )) || { echo "there are no lists in cities/" >&2; exit 1; }
  if [[ ! -t 0 ]]; then
    echo "add the list to use, e.g. $0 $image $category ${lists[0]}" >&2
    printf '  %s\n' "${lists[@]}" >&2
    exit 1
  fi
  PS3="Number of the list: "
  select list in "${lists[@]}"; do [[ -n "$list" ]] && break; done
  [[ -n "$list" ]] || exit 1
fi
[[ -f "$list" ]] || { echo "there is no file $list" >&2; exit 1; }
mapfile -t lines < <(tr -d '\r' < "$list" | grep -vE '^[[:space:]]*(#|$)')
say "Using $list: ${#lines[@]} cities"
touch "$finished"
blocks=0

for line in "${lines[@]}"; do
  IFS='|' read -r city state <<< "$line"
  # Older versions saved only the city name.
  grep -qxF -e "$city|$state" -e "$city" "$finished" && continue
  while true; do
    say "START $city"
    ./country.sh run "$image" "$city" "$category" "$state" < /dev/null
    case $? in
      0)
        echo "$city|$state" >> "$finished"
        blocks=0
        say "DONE $city, next city in $gap"
        sleep "$gap"
        break ;;
      3)
        blocks=$((blocks + 1))
        if (( blocks == 3 )); then
          say "STOPPED: blocked 3 times in a row at $city"
          exit 3
        fi
        say "BLOCKED at $city, trying it again in $block_gap"
        sleep "$block_gap" ;;
      130|137|143)
        say "STOPPED by hand at $city"
        exit 0 ;;
      *)
        say "FAILED $city"
        sleep 60
        break ;;
    esac
  done
done
say "All cities done"
