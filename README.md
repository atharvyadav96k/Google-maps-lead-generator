# Google Maps Lead Generator

## About

Google Maps Lead Generator is a Go-based tool that searches Google Maps for businesses and collects lead details such as name, category, address, phone number, website, rating, reviews, location, and available email addresses. It can export collected results directly to Google Sheets through a Google Apps Script webhook.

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

Cities with fewer than 10 mapped localities are also searched on a grid of points across the city. Places far outside the city are left out, because Google mixes in results from near the computer that is searching.

`CITY_DENSITY` (people per km²) sets how large a city is assumed to be when its boundary is unclear: 10000 for India and 2000 elsewhere, unless you set it when building.

The images contain OpenStreetMap data, © OpenStreetMap contributors, under the [ODbL](https://www.openstreetmap.org/copyright).

## Google Sheets setup

Use the provided script in [`sheet-script/sheet-script.gs`](sheet-script/sheet-script.gs). It creates or updates a `Leads` tab, prevents duplicate entries using the Google Maps link, and returns the number of added rows.

1. Open the Google Sheet where leads should be saved and select **Extensions > Apps Script**.
2. Replace the default code with the contents of the script, and change `TOKEN` to a private token of your choice. Set the same token as `SHEET_TOKEN` in `.env`.
3. Select **Deploy > New deployment**, choose **Web app**, set **Execute as** to your account, and configure access according to your organization's policy.
4. Copy the generated web app URL into `SHEET_URL` in `.env`.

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
