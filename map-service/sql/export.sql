-- Builds export_city and export_area, which osm.sh writes to the scraper's SQLite file.
SET client_min_messages = warning;

CREATE TEMP TABLE state_tile AS
SELECT b.location_id, b.area_km2, ST_Subdivide(b.geom, 256) AS geom
FROM osm.boundaries b WHERE b.admin_level = 4;
CREATE INDEX ON state_tile USING gist (geom);
ANALYZE state_tile;

-- Some map files lack a state's border, such as New York's. US counties name their state by number.
CREATE TEMP TABLE us_state (fips text PRIMARY KEY, code text, name text);
INSERT INTO us_state VALUES
    ('01', 'AL', 'Alabama'), ('02', 'AK', 'Alaska'), ('04', 'AZ', 'Arizona'), ('05', 'AR', 'Arkansas'),
    ('06', 'CA', 'California'), ('08', 'CO', 'Colorado'), ('09', 'CT', 'Connecticut'), ('10', 'DE', 'Delaware'),
    ('11', 'DC', 'District of Columbia'), ('12', 'FL', 'Florida'), ('13', 'GA', 'Georgia'), ('15', 'HI', 'Hawaii'),
    ('16', 'ID', 'Idaho'), ('17', 'IL', 'Illinois'), ('18', 'IN', 'Indiana'), ('19', 'IA', 'Iowa'),
    ('20', 'KS', 'Kansas'), ('21', 'KY', 'Kentucky'), ('22', 'LA', 'Louisiana'), ('23', 'ME', 'Maine'),
    ('24', 'MD', 'Maryland'), ('25', 'MA', 'Massachusetts'), ('26', 'MI', 'Michigan'), ('27', 'MN', 'Minnesota'),
    ('28', 'MS', 'Mississippi'), ('29', 'MO', 'Missouri'), ('30', 'MT', 'Montana'), ('31', 'NE', 'Nebraska'),
    ('32', 'NV', 'Nevada'), ('33', 'NH', 'New Hampshire'), ('34', 'NJ', 'New Jersey'), ('35', 'NM', 'New Mexico'),
    ('36', 'NY', 'New York'), ('37', 'NC', 'North Carolina'), ('38', 'ND', 'North Dakota'), ('39', 'OH', 'Ohio'),
    ('40', 'OK', 'Oklahoma'), ('41', 'OR', 'Oregon'), ('42', 'PA', 'Pennsylvania'), ('44', 'RI', 'Rhode Island'),
    ('45', 'SC', 'South Carolina'), ('46', 'SD', 'South Dakota'), ('47', 'TN', 'Tennessee'), ('48', 'TX', 'Texas'),
    ('49', 'UT', 'Utah'), ('50', 'VT', 'Vermont'), ('51', 'VA', 'Virginia'), ('53', 'WA', 'Washington'),
    ('54', 'WV', 'West Virginia'), ('55', 'WI', 'Wisconsin'), ('56', 'WY', 'Wyoming'), ('72', 'PR', 'Puerto Rico');
CREATE TEMP TABLE county_tile AS
SELECT u.code, u.name, ST_Subdivide(b.geom, 256) AS geom
FROM osm.boundaries b JOIN osm.locations l ON l.id = b.location_id JOIN us_state u ON u.fips = l.state_fips;
CREATE INDEX ON county_tile USING gist (geom);
ANALYZE county_tile;

CREATE TEMP TABLE export_city AS
SELECT c.id, COALESCE(c.name_en, c.name) AS name, c.search_text AS names,
       COALESCE(s.name_en, s.name, u.name) AS state,
       COALESCE(s.search_text, '|' || lower(u.code) || '|' || lower(u.name) || '|') AS state_names,
       osm.place_rank(c.place_type) AS place_rank, COALESCE(c.population, 0) AS population,
       round(c.latitude::numeric, 6) AS latitude, round(c.longitude::numeric, 6) AS longitude
FROM osm.locations c
LEFT JOIN LATERAL (SELECT t.location_id FROM state_tile t WHERE ST_Intersects(t.geom, c.geom)
                   ORDER BY t.area_km2 DESC LIMIT 1) t ON true
LEFT JOIN osm.locations s ON s.id = t.location_id
LEFT JOIN LATERAL (SELECT k.code, k.name FROM county_tile k
                   WHERE t.location_id IS NULL AND ST_Intersects(k.geom, c.geom) LIMIT 1) u ON true
WHERE c.canonical_id IS NULL AND c.place_type IN ('city', 'town')
  -- A building-sized shape tagged as a city is a mapping mistake when the real one is nearby.
  AND NOT (EXISTS (SELECT 1 FROM osm.boundaries b WHERE b.location_id = c.boundary_id AND b.area_km2 < 1)
           AND EXISTS (SELECT 1 FROM osm.locations o
                       LEFT JOIN osm.boundaries b ON b.location_id = o.boundary_id
                       WHERE o.id <> c.id AND o.canonical_id IS NULL AND o.place_type IN ('city', 'town')
                         AND o.name = c.name AND COALESCE(b.area_km2, 1) >= 1
                         AND ST_DWithin(o.geom, c.geom, 0.25)));

CREATE TEMP TABLE city_locality AS
SELECT x.city_id, COALESCE(l.name_en, l.name) AS name, l.geom, l.latitude, l.longitude,
       row_number() OVER (PARTITION BY x.city_id
                          ORDER BY osm.place_rank(l.place_type), l.population DESC NULLS LAST, l.name, l.id) AS position,
       count(*) OVER (PARTITION BY x.city_id) AS total
FROM osm.city_localities x JOIN osm.locations l ON l.id = x.locality_id;
CREATE INDEX ON city_locality (city_id);
ANALYZE city_locality;

-- Cities with few mapped localities are also covered by a grid of at most about 40 points.
CREATE TEMP TABLE sparse AS
SELECT c.id, c.geom AS center, a.geom AS area, a.km2, GREATEST(2.5, sqrt(a.km2 / 40)) AS step_km
FROM osm.locations c
JOIN export_city e ON e.id = c.id
LEFT JOIN osm.boundaries b ON b.location_id = c.boundary_id AND b.area_km2 >= 1
CROSS JOIN LATERAL (SELECT GREATEST(COALESCE(c.population, 0) / :density::numeric,
                                    CASE c.place_type WHEN 'city' THEN 78 ELSE 12 END) AS km2) g
CROSS JOIN LATERAL (SELECT COALESCE(b.geom, ST_Buffer(c.geom::geography, sqrt(g.km2 / pi()) * 1000)::geometry) AS geom,
                           COALESCE(b.area_km2, g.km2) AS km2) a
WHERE COALESCE((SELECT max(total) FROM city_locality l WHERE l.city_id = c.id), 0) < 10;

CREATE TEMP TABLE grid AS
SELECT s.id AS city_id, p.geom, CASE WHEN s.step_km > 5 THEN 13 ELSE 14 END AS zoom,
       row_number() OVER (PARTITION BY s.id ORDER BY ST_Distance(p.geom, s.center)) AS position
FROM sparse s
CROSS JOIN LATERAL (SELECT s.step_km / 111.32 AS dy,
                           s.step_km / (111.32 * cos(radians(ST_Y(s.center)))) AS dx) d
CROSS JOIN LATERAL (
    SELECT s.center AS geom
    UNION ALL
    SELECT ST_Translate(s.center, i * d.dx, j * d.dy)
    FROM generate_series(floor((ST_XMin(s.area) - ST_X(s.center)) / d.dx)::int,
                         ceil((ST_XMax(s.area) - ST_X(s.center)) / d.dx)::int) i,
         generate_series(floor((ST_YMin(s.area) - ST_Y(s.center)) / d.dy)::int,
                         ceil((ST_YMax(s.area) - ST_Y(s.center)) / d.dy)::int) j
    WHERE (i, j) <> (0, 0)
      AND ST_Intersects(s.area, ST_Translate(s.center, i * d.dx, j * d.dy))) p
WHERE ST_Equals(p.geom, s.center)
   OR NOT EXISTS (SELECT 1 FROM city_locality l WHERE l.city_id = s.id
                  AND ST_DistanceSphere(l.geom, p.geom) < s.step_km * 500);

-- A grid point has no name; it is searched by its coordinates.
CREATE TEMP TABLE export_area AS
SELECT city_id, position, name, round(latitude::numeric, 6) AS latitude,
       round(longitude::numeric, 6) AS longitude, 0 AS zoom
FROM city_locality
UNION ALL
SELECT g.city_id, g.position + COALESCE((SELECT max(total) FROM city_locality l WHERE l.city_id = g.city_id), 0),
       '', round(ST_Y(g.geom)::numeric, 6), round(ST_X(g.geom)::numeric, 6), g.zoom
FROM grid g;
