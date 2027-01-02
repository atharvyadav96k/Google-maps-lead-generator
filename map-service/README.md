# Map service

Offline location search for India. It downloads OpenStreetMap data once, imports
it into PostgreSQL, and serves it through a small Go API. Nothing calls Nominatim
or Overpass at runtime.

## Requirements

- The `leadgen-postgres` container (PostGIS 17-3.5) running
- `osmium-tool`, `curl`, `jq` and Go: `sudo apt-get install -y osmium-tool curl jq`
- About 2.5 GB of free disk space for the map file and extract

The Docker setup in the repository root starts from `sql/seed.sql.xz`, a copy of the
imported places without the boundary shapes, which the API does not need. Use the
steps below only to import newer map data.

## Quick start

```bash
cd map-service
./osm.sh all        # download, extract, import; finished steps are skipped
./osm.sh verify     # check the imported data
./osm.sh api        # serve on 127.0.0.1:8080
./osm.sh test-api   # in a second terminal
```

## Commands

| Command | What it does |
| --- | --- |
| `./osm.sh status` | Map file and size, extracted JSON, last imports |
| `./osm.sh search Kothrud` | Find a locality by name |
| `./osm.sh suburbs Pune` | Suburbs of a city (leave out the city for all of India) |
| `./osm.sh neighbourhoods Pune` | Neighbourhoods of a city |
| `./osm.sh list ward Pune` | Any other type: `village`, `ward`, `locality`, ... |
| `./osm.sh count` | Locations by type |
| `./osm.sh update` | Get a newer map file, if there is one, and re-import it |
| `COUNTRY=India ./osm.sh export` | Write the SQLite file that the country images use; needs `sqlite3` |
| `./osm.sh seed` | Save the imported data to `sql/seed.sql.xz` for new machines |

An interrupted download resumes when you run the command again. An import runs in
one transaction, so if it fails, the previous data stays in place. Location IDs
stay the same across updates.

## API

| Endpoint | Returns |
| --- | --- |
| `GET /api/locations/search?q=Kothrud` | Locations whose name matches; exact matches first |
| `GET /api/locations/discover?city=Pune` | Every locality in a city |
| `GET /api/locations/children?parent_id=123` | Locations directly below another one |

All three accept `limit` (1 to 1000, default 100), `offset`, and `type`, for example
`type=suburb,neighbourhood`. The response includes `total` for paging.

City names repeat across states. `discover` uses the most important match and lists
the others in `other_matches`; request one of those with `city_id=<id>`.

## How a city's area is chosen

OpenStreetMap has no municipal boundary for many Indian cities. The importer uses
the first of these that exists:

1. A municipal boundary (level 8), city polygon or level 9 area with the city's name.
2. A larger area with the city's name, if its size is plausible for the population.
   Pune uses "Pune City Subdistrict", which is smaller than today's municipal limits.
3. A circle sized from the population, at `CITY_DENSITY` people per km² (10,000 for India,
   2,000 elsewhere).

The `city` object in the response shows which one was used: `area_source` is
`osm_boundary` or `estimated_radius`, and `boundary_name` names the boundary.

## Database

Everything is in the `osm` schema, separate from business data.

| Table | Contents |
| --- | --- |
| `osm.locations` | Every named place, ward and administrative area |
| `osm.boundaries` | Polygons for the locations that have one |
| `osm.boundary_members` | Label, admin centre and subarea links from OSM |
| `osm.city_localities` | Which localities belong to which city or town |
| `osm.imports` | Import history |

`canonical_id` is set on a location that repeats another one, such as a suburb that
is also mapped as a ward. The API leaves those out.

## Licence

Map data © OpenStreetMap contributors, available under the
[Open Database License](https://www.openstreetmap.org/copyright). Show this
attribution wherever you display the data. If you publicly share a database derived
from it, that database must be offered under the ODbL too. This applies to
`sql/seed.sql.xz`, which is offered under the ODbL. API responses include the
attribution text.
