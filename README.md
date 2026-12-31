# Google Maps Lead Generator

## About

Google Maps Lead Generator is a Go-based tool that searches Google Maps for businesses and collects lead details such as name, category, address, phone number, website, rating, reviews, location, and available email addresses. It can export collected results directly to Google Sheets through a Google Apps Script webhook.

The tool can help sales teams, agencies, researchers, and local businesses build targeted lead lists. It is suitable for prospecting, market research, competitor discovery, and creating business directories. Users should use it responsibly and comply with Google Maps terms, applicable laws, and data protection requirements.

## Setup

Setup instructions for running the lead scraper and exporting results to Google Sheets.

## Prerequisites

Before starting, install:

- Go (use the version declared in `src/go.mod`)
- PostgreSQL only if you want to prepare a city database
- `wget` or `curl` and `unzip` for downloading GeoNames data
- A Google account with access to Google Sheets and Google Apps Script

## 1. Install Go dependencies

From the repository root:

```bash
cd src
go mod tidy
```

## 2. Install the browser used by the scraper

```bash
cd src
go run github.com/mxschmitt/playwright-go/cmd/playwright@v0.6401.0 install --with-deps chromium
```

On Linux, if package installation reports missing system libraries, run the command with a user that has permission to install system packages.

## 3. Configure the search and Google Sheets webhook

The scraper looks up the localities of a city and runs one search in each, such as `Cafe in Kothrud, Pune`. Set what to search for at the top of `src/main.go`:

```go
var (
	category = helpers.EnvOr("CATEGORY", "Cafe")
	city     = helpers.EnvOr("CITY", "Pune")
)
```

You can also set them for a single run: `CATEGORY=Gym CITY=Mumbai go run .`

The localities come from the location API, which must be running before you start the scraper. See [`map-service/`](map-service/README.md) for the one-time setup.

The Google Apps Script webhook values are also in `src/main.go`:

```go
var sheet_url = "YOUR_APPS_SCRIPT_WEB_APP_URL"
var sheet_token = "YOUR_SECRET_TOKEN"
```

Replace both values with credentials for your own deployment. Do not commit real webhook credentials.

The existing `.env` file is not loaded by the current Go code. Until the code is updated to read environment variables, configure `sheet_url` and `sheet_token` directly in `src/main.go`.

### Google Apps Script setup

Use the provided script in [`sheet-script/sheet-script.gs`](sheet-script/sheet-script.gs). It creates or updates a `Leads` tab, writes the lead column headers, prevents duplicate entries using the Google Maps link, and returns the number of added rows.

1. Open the Google Sheet where leads should be saved.
2. In the sheet, select **Extensions > Apps Script**.
3. Replace the default Apps Script code with the contents of [`sheet-script/sheet-script.gs`](sheet-script/sheet-script.gs).
4. Change the `TOKEN` value in the script to a private token of your choice. Set the same token in `sheet_token` in `src/main.go`.
5. Save the script project. You can change `TAB_NAME` if you prefer a sheet tab name other than `Leads`.
6. Select **Deploy > New deployment**.
7. Choose **Web app** as the deployment type.
8. Set **Execute as** to your account and configure access according to your organization's policy.
9. Deploy the script and copy the generated web app URL.
10. Set `sheet_url` in `src/main.go` to the deployed web app URL.

If the repository or script contains a previously used real token or web app URL, revoke or rotate it before deployment.

## 4. Run the scraper

Start the location API in one terminal:

```bash
cd map-service
./osm.sh api
```

Then, in a second terminal, from `src`:

```bash
go run .
```

Results are saved to the sheet after every 5 localities. If a save fails, those places are sent again with the next batch. Pressing `Ctrl+C` saves what was found so far and stops.

## Run with Docker

Docker runs the location API and the scraper. They use the `leadgen-postgres` container already on this machine, with the map data imported as described in [`map-service/`](map-service/README.md). This setup needs Linux, because it uses host networking.

Create `db.env` in the repository root once. Git ignores it:

```bash
PGUSER=your_database_user
PGPASSWORD=your_database_password
PGDATABASE=leadgen
```

Then:

```bash
docker compose --profile scrape build                      # once, and after code changes
docker compose up -d                                       # start the API; it restarts by itself
docker compose run --rm scraper                            # scrape cafes in Pune
CATEGORY=Gym CITY=Mumbai docker compose run --rm scraper   # scrape something else
docker compose down                                        # stop the API; the database keeps running
```

Stop any `./osm.sh api` running in a terminal first, because both use port 8080.

`SHEET_URL` and `SHEET_TOKEN` can be set the same way to use another sheet. The values in `src/main.go` are compiled into the scraper image, so do not push that image to a public registry.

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

[`map-service/`](map-service/README.md) imports OpenStreetMap data for India into PostgreSQL and serves a small API that finds localities by name or lists every locality in a city, such as Pune. The lead scraper uses it to decide where to search.

```bash
cd map-service
./osm.sh all
./osm.sh api
```

## Troubleshooting

- **Browser install fails:** Re-run the Playwright browser command with system dependency installation enabled.
- **No places are found:** Change the search query, verify internet access, and try a lower scrape depth or fewer concurrent jobs.
- **The Google Sheets upload fails:** Confirm that the Apps Script URL is a deployed web app URL, the token matches, and the script returns HTTP 200 JSON.
- **The script reports an HTTP status error:** Re-deploy the Apps Script and copy the new web app URL into `src/main.go`.
- **GeoNames import reports permissions:** Use `\copy` in `psql` for a file on your local machine, or give PostgreSQL's server process read access to the file path.
