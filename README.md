# Google Maps Lead Generator

## About

Google Maps Lead Generator is a Go-based tool that searches Google Maps for businesses and collects lead details such as name, category, address, phone number, website, rating, reviews and location. It marks which businesses have no website of their own. Results are saved as Excel files on your computer, or sent to Google Sheets through a Google Apps Script webhook.

The tool can help sales teams, agencies, researchers, and local businesses build targeted lead lists. It is suitable for prospecting, market research, competitor discovery, and creating business directories. Users should use it responsibly and comply with Google Maps terms, applicable laws, and data protection requirements.

## Quick start

You need Git and Docker with Compose on the machine.

1. Clone the repo:

   ```bash
   git clone https://github.com/atharvyadav96k/Google-maps-lead-generator.git
   cd Google-maps-lead-generator
   ```

2. Put your `.env` file in this folder. For a new one, copy `.env.example` to `.env` and fill it in. Git ignores `.env`; never commit it.

3. Run it:

   ```bash
   docker compose run --rm --build scraper
   ```

It starts the database, loads the map data on the first run, starts the location API, asks what to search for and in which city, then scrapes into your Google Sheet. The first run takes longer because it downloads the images and a browser.

To skip the questions: `CATEGORY=Gym CITY=Mumbai docker compose run --rm --build scraper`

Results are saved to the sheet after every 5 localities. If a save fails, those places are sent again with the next batch. Pressing `Ctrl+C` saves what was found so far and stops.

The database and API keep running between scrapes. `docker compose down` stops them and keeps the data; `docker compose down -v` also deletes the database. The database gets a free port on `127.0.0.1`; set `DB_PORT=5432` in `.env` for a fixed one.

## One image per country

Build an image that holds the scraper and one country's cities, then run it without a database or API:

```bash
./country.sh build usa north-america/us "United States"   # leadgen:usa
./country.sh run usa Austin Gym Texas                     # container leadgen-usa-austin-gym
```

The second argument of `build` is a [Geofabrik](https://download.geofabrik.de/) region or the full URL of any `.osm.pbf` file, and the third is the country name used in the searches. The whole USA is a 12.4 GB download; a single state such as `north-america/us/california` is much smaller. The map stays in Docker's build cache, so later builds skip the download until Docker clears that cache. `MAP_REFRESH=1` gets a newer map.

`run` asks for the city and category if you leave them out, and for the state when several states have a city with that name. To run several at once, start each in the background:

```bash
DETACH=1 ./country.sh run usa Austin Gym Texas
./country.sh list                                # what each container is doing
./country.sh logs leadgen-usa-austin-gym
./country.sh stop leadgen-usa-austin-gym         # saves what was found, then stops
```

Leads are saved on this computer, in `~/Documents/data` or the folder in `DATA_DIR`; nothing is sent to Google Sheets:

```
<country> / <business type> / <state>.xlsx / <city> (tab)
```

The `Lead Type` column says `No website`, `Social page only`, `Free or shared page` (Linktree, Wix, Just Eat and similar) or `Own website`. It is decided from the link on Google Maps; the website itself is never opened, so no emails are collected. The lists of sites are in [`website.go`](src/services/website.go). Close a file in Excel before the scraper adds to it, or saving there can undo the new leads.

To work through a list of cities, one at a time:

```bash
nohup ./cities.sh usa "Dentist,Cafe" cities/usa.txt > usa.log 2>&1 &
./cities.sh status      # how much is done, what is running, how long is left
```

The three arguments are the image, one or more business types and a text file with one `City|State` per line. At most two of these commands scrape at the same time (`MAX_LISTS`); the others wait for their turn. Without the file, the script asks which list in `cities/` to use. Run the same command again after a restart; finished cities are skipped. `GAP=1h` adds a wait between cities.

The scraper opens 3 browser pages at once and restarts each browser after 10 pages, because browsers keep growing. It peaks at about 1.4 GB of memory. `PAGES=6` needs about 2.2 GB. `MEMORY` (normally `3g`) is the most one scraper may use. Each place is opened once per city. When Google shows its "unusual traffic" page, or two batches in a row show nothing, the scraper saves what it has and stops with `BLOCKED`. `cities.sh` then waits 12 hours (`BLOCK_GAP`) before trying that city again, and gives up after three blocks in a row.

Cities with fewer than 10 mapped localities are also searched on a grid of points across the city. Places far outside the city are left out, because Google mixes in results from near the computer that is searching.

`CITY_DENSITY` (people per km²) sets how large a city is assumed to be when its boundary is unclear: 10000 for India and 2000 elsewhere, unless you set it when building.

The images contain OpenStreetMap data, © OpenStreetMap contributors, under the [ODbL](https://www.openstreetmap.org/copyright).

## Google Sheets setup

The script in [`sheet-script/sheet-script.gs`](sheet-script/sheet-script.gs) saves leads in your Google Drive, creating folders, sheets and tabs as needed:

```
Leads / <country> / <business type> / <state> (Google Sheet) / <city> (tab)
```

1. Open [script.google.com](https://script.google.com) with the Google account that should own the leads, select **New project**, and replace the sample code with the script.
2. Change `TOKEN` to a long random secret and save. Set the same value as `SHEET_TOKEN` in `.env`.
3. Choose the `setup` function, select **Run**, and allow access. It creates the `Leads` folder.
4. Select **Deploy > New deployment > Web app**, set **Execute as** to **Me** and **Who has access** to **Anyone**. Requests without the token are rejected.
5. Copy the web app URL into `SHEET_URL` in `.env`.

After changing the script later, use **Deploy > Manage deployments > Edit > New version**, which keeps the same URL.

Only places with a phone number or a real email are saved; placeholder emails such as `user@domain.com` are removed first. A place already in the city's tab is skipped.

## Run without Docker for the scraper

For development, with Go (the version in `src/go.mod`) installed. Install the browser once:

```bash
cd src
go run github.com/mxschmitt/playwright-go/cmd/playwright@v0.6401.0 install --with-deps chromium
```

Start the database with `docker compose up -d db`, then the API with `./osm.sh api` in `map-service`. In a second terminal, from `src`:

```bash
set -a; . ../.env; set +a
go run .
```

## Optional: Prepare a PostgreSQL city table

The scraper does not require this city table for its current execution. Use these steps only if you are maintaining a local GeoNames India city dataset.

### Download India city data

```bash
cd /tmp
curl -O https://download.geonames.org/export/dump/IN.zip
unzip IN.zip
```

This creates `IN.txt` in the download directory.

### Create the staging table

Connect to PostgreSQL and run:

```sql
CREATE TABLE geonames_staging (
    geonameid BIGINT,
    name TEXT,
    asciiname TEXT,
    alternatenames TEXT,
    latitude DOUBLE PRECISION,
    longitude DOUBLE PRECISION,
    feature_class CHAR(1),
    feature_code TEXT,
    country_code CHAR(2),
    cc2 TEXT,
    admin1_code TEXT,
    admin2_code TEXT,
    admin3_code TEXT,
    admin4_code TEXT,
    population BIGINT,
    elevation INTEGER,
    dem INTEGER,
    timezone TEXT,
    modification_date DATE
);
```

### Import the GeoNames file

For a server-side PostgreSQL file path:

```sql
COPY geonames_staging
FROM '/absolute/path/to/IN.txt'
WITH (
    FORMAT text,
    DELIMITER E'\t',
    NULL ''
);
```

For a local file accessed from `psql`, use:

```sql
\copy geonames_staging FROM '/absolute/path/to/IN.txt' WITH (FORMAT text, DELIMITER E'\t', NULL '')
```

Verify the import:

```sql
SELECT COUNT(*) FROM geonames_staging;
```

### Create the city table

```sql
CREATE TABLE cities (
    id BIGSERIAL PRIMARY KEY,
    geoname_id BIGINT UNIQUE NOT NULL,
    name TEXT NOT NULL,
    ascii_name TEXT,
    country_code CHAR(2) NOT NULL,
    admin1_code TEXT,
    admin2_code TEXT,
    population BIGINT DEFAULT 0,
    latitude DOUBLE PRECISION,
    longitude DOUBLE PRECISION,
    feature_code TEXT,
    is_active BOOLEAN DEFAULT TRUE,
    created_at TIMESTAMPTZ DEFAULT NOW(),
    updated_at TIMESTAMPTZ DEFAULT NOW()
);
```

Create indexes:

```sql
CREATE INDEX idx_cities_country ON cities(country_code);
CREATE INDEX idx_cities_population ON cities(population DESC);
CREATE INDEX idx_cities_name ON cities(name);
```

Insert populated Indian places with at least 100,000 residents:

```sql
INSERT INTO cities (
    geoname_id,
    name,
    ascii_name,
    country_code,
    admin1_code,
    admin2_code,
    population,
    latitude,
    longitude,
    feature_code
)
SELECT
    geonameid,
    name,
    asciiname,
    country_code,
    admin1_code,
    admin2_code,
    COALESCE(population, 0),
    latitude,
    longitude,
    feature_code
FROM geonames_staging
WHERE feature_class = 'P'
  AND country_code = 'IN'
  AND population >= 100000
ON CONFLICT (geoname_id) DO NOTHING;
```

## Location service

[`map-service/`](map-service/README.md) imports OpenStreetMap data for India into PostgreSQL and serves a small API that finds localities by name or lists every locality in a city, such as Pune. The lead scraper uses it to decide where to search. Docker loads a ready-made copy of this data, so you only need the import to refresh it.

## Troubleshooting

- **Browser install fails:** Re-run the Playwright browser command with system dependency installation enabled.
- **No places are found:** Change the search query, verify internet access, and try a lower scrape depth or fewer concurrent jobs.
- **The Google Sheets upload fails:** Confirm that the Apps Script URL is a deployed web app URL, the token matches, and the script returns HTTP 200 JSON.
- **The script reports an HTTP status error:** Re-deploy the Apps Script and copy the new web app URL into `.env`.
- **The database never becomes healthy on the first run:** The data load was probably interrupted. If the database holds nothing else you need, run `docker compose down -v` and start again.
- **GeoNames import reports permissions:** Use `\copy` in `psql` for a file on your local machine, or give PostgreSQL's server process read access to the file path.
