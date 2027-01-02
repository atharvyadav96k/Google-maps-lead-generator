\set ON_ERROR_STOP on
SET client_min_messages = warning;
BEGIN;
SET LOCAL work_mem = '256MB';
SET LOCAL maintenance_work_mem = '256MB';
SET LOCAL max_parallel_workers_per_gather = 4;

\echo '  1/6 reading features'
CREATE TEMP TABLE feature ON COMMIT DROP AS
SELECT DISTINCT ON (osm_type, osm_id) *,
       CASE WHEN GeometryType(geom) = 'MULTIPOLYGON' THEN ST_Area(geom::geography) / 1e6 END AS area_km2
FROM (
    SELECT p->>'@type' AS osm_type,
           (p->>'@id')::bigint AS osm_id,
           COALESCE(p->>'name', p->>'name:en') AS name,
           p->>'name:en' AS name_en,
           '|' || (SELECT string_agg(DISTINCT replace(osm.norm(n), '|', ' '), '|')
                   FROM unnest(ARRAY[p->>'name', p->>'name:en', p->>'official_name', p->>'short_name']
                        || string_to_array(p->>'alt_name', ';') || string_to_array(p->>'alt_name:en', ';')
                        || string_to_array(p->>'old_name', ';') || string_to_array(p->>'old_name:en', ';')
                        -- State codes such as CA, from US-CA.
                        || CASE WHEN p->>'admin_level' = '4' THEN ARRAY[split_part(p->>'ISO3166-2', '-', 2)] END) n
                   WHERE btrim(n) <> '') || '|' AS search_text,
           CASE WHEN p->>'place' IN ('city','town','village','suburb','neighbourhood',
                                     'quarter','locality','hamlet') THEN p->>'place'
                -- Municipal wards, and localities such as Kothrud in Pune that
                -- are mapped only as a local authority. Skip bare ward numbers.
                WHEN p->>'boundary' = 'local_authority' AND COALESCE(p->>'admin_level', '10') IN ('9', '10', '11')
                     AND COALESCE(p->>'name', p->>'name:en') !~ '^[\d\s]+$' THEN 'ward' END AS place_type,
           CASE WHEN p->>'boundary' IN ('administrative', 'local_authority') AND p->>'admin_level' ~ '^\d{1,2}$'
                THEN (p->>'admin_level')::smallint END AS admin_level,
           CASE WHEN p->>'admin_level' = '6'
                THEN left(COALESCE(p->>'nist:state_fips', p->>'nist:fips_code', p->>'FIPS'), 2) END AS state_fips,
           CASE WHEN p->>'population' ~ '^[\d, ]{1,14}$'
                THEN NULLIF(regexp_replace(p->>'population', '\D', '', 'g'), '')::bigint END AS population,
           CASE WHEN GeometryType(g) = 'POINT' THEN g
                WHEN ST_IsValid(g) THEN ST_Multi(g)
                ELSE ST_Multi(ST_CollectionExtract(ST_MakeValid(g), 3)) END AS geom
    FROM (SELECT doc->'properties' AS p, ST_GeomFromGeoJSON(doc->'geometry') AS g
          FROM osm.staging_features
          WHERE doc->'properties' ?| ARRAY['place', 'boundary']
            -- Planning overlays that cut across the real hierarchy.
            AND NOT (doc->'properties'->>'boundary' = 'local_authority'
                     AND COALESCE(doc->'properties'->>'local_authority:IN', '') IN ('metropolitan_area', 'block_panchayat'))
          OFFSET 0) d
) f
WHERE btrim(name) <> '' AND NOT ST_IsEmpty(geom)
  AND (place_type IS NOT NULL
       OR (admin_level IS NOT NULL AND GeometryType(geom) = 'MULTIPOLYGON'))
ORDER BY osm_type, osm_id;

\echo '  2/6 saving locations and boundaries'
INSERT INTO osm.locations AS l (osm_type, osm_id, name, name_en, search_text, place_type,
                                admin_level, state_fips, population, latitude, longitude, geom, source)
SELECT osm_type, osm_id, name, name_en, search_text, COALESCE(place_type, 'administrative'),
       admin_level, state_fips, population, ST_Y(pt), ST_X(pt), pt, :'source'
FROM feature, LATERAL (SELECT ST_PointOnSurface(geom) AS pt) s
ON CONFLICT (osm_type, osm_id) DO UPDATE SET
    name = EXCLUDED.name, name_en = EXCLUDED.name_en, search_text = EXCLUDED.search_text,
    place_type = EXCLUDED.place_type, admin_level = EXCLUDED.admin_level,
    state_fips = EXCLUDED.state_fips,
    population = EXCLUDED.population, latitude = EXCLUDED.latitude,
    longitude = EXCLUDED.longitude, geom = EXCLUDED.geom, source = EXCLUDED.source,
    parent_id = NULL, boundary_id = NULL, canonical_id = NULL, updated_at = now();

DELETE FROM osm.locations l
WHERE l.source = :'source'
  AND NOT EXISTS (SELECT 1 FROM feature f WHERE f.osm_type = l.osm_type AND f.osm_id = l.osm_id);

DELETE FROM osm.boundaries b USING osm.locations l
WHERE l.id = b.location_id AND l.source = :'source';
INSERT INTO osm.boundaries (location_id, admin_level, area_km2, geom)
SELECT l.id, f.admin_level, f.area_km2, f.geom
FROM feature f JOIN osm.locations l USING (osm_type, osm_id)
WHERE f.area_km2 IS NOT NULL;

DELETE FROM osm.boundary_members m USING osm.locations l
WHERE l.id = m.boundary_id AND l.source = :'source';
INSERT INTO osm.boundary_members (boundary_id, member_id, role)
SELECT DISTINCT b.id, m.id, s.role
FROM osm.staging_members s
JOIN osm.locations b ON b.osm_type = 'relation' AND b.osm_id = s.boundary_osm_id
JOIN osm.locations m ON m.osm_id = s.member_osm_id
 AND m.osm_type = CASE s.member_type WHEN 'n' THEN 'node' WHEN 'w' THEN 'way' ELSE 'relation' END
WHERE b.id <> m.id;

ANALYZE osm.locations;
ANALYZE osm.boundaries;

\echo '  3/6 finding which boundaries contain each location'
CREATE TEMP TABLE tile ON COMMIT DROP AS
SELECT location_id, admin_level, area_km2, ST_Subdivide(geom, 256) AS geom FROM osm.boundaries
WHERE admin_level IS DISTINCT FROM 2;
CREATE INDEX ON tile USING gist (geom);
ANALYZE tile;

CREATE TEMP TABLE inside ON COMMIT DROP AS
SELECT DISTINCT l.id AS location_id, t.location_id AS area_id, t.admin_level, t.area_km2
FROM osm.locations l JOIN tile t ON ST_Intersects(t.geom, l.geom)
WHERE t.location_id <> l.id;
CREATE INDEX ON inside (location_id);
CREATE INDEX ON inside (area_id);
ANALYZE inside;

\echo '  4/6 matching places to their boundaries and removing duplicates'
CREATE TEMP TABLE area_name ON COMMIT DROP AS
SELECT DISTINCT b.location_id AS area_id, v.name
FROM osm.boundaries b
JOIN osm.locations l ON l.id = b.location_id,
LATERAL unnest(string_to_array(btrim(l.search_text, '|'), '|')) n,
LATERAL (VALUES (n), (regexp_replace(n,
    '(\s+(city|town|urban|municipal|muncipal|corporation|municipality|council|nagar nigam|mahanagar palika|nagar palika|nagar parishad|nagar panchayat|boundary|limits|subdistrict|sub-district|taluka|taluk|tehsil|tahsil|mandal))+$', ''))) v(name);

CREATE TEMP TABLE expected ON COMMIT DROP AS
SELECT id, place_type, geom, population,
       GREATEST(COALESCE(population / :density::numeric, 0),
                CASE place_type WHEN 'city' THEN 78 ELSE 12 END) AS km2
FROM osm.locations WHERE place_type IN ('city', 'town');

CREATE TEMP TABLE place_name ON COMMIT DROP AS
SELECT l.id AS place_id, n.name
FROM osm.locations l, unnest(string_to_array(btrim(l.search_text, '|'), '|')) n(name)
WHERE l.osm_type = 'node' AND l.place_type <> 'administrative';
ANALYZE area_name;
ANALYZE place_name;
ANALYZE expected;

CREATE TEMP TABLE match ON COMMIT DROP AS
SELECT i.location_id AS place_id, i.area_id, i.admin_level, i.area_km2
FROM (SELECT p.place_id, a.area_id
      FROM place_name p
      JOIN inside i ON i.location_id = p.place_id
      JOIN area_name a ON a.area_id = i.area_id AND a.name = p.name
      UNION
      SELECT m.member_id, m.boundary_id
      FROM osm.boundary_members m JOIN osm.locations l ON l.id = m.member_id
      WHERE m.role = 'label' AND l.osm_type = 'node' AND l.place_type <> 'administrative') c
JOIN inside i ON i.location_id = c.place_id AND i.area_id = c.area_id
LEFT JOIN expected e ON e.id = c.place_id
WHERE CASE WHEN e.id IS NULL            THEN COALESCE(i.admin_level, 9) >= 8
           WHEN i.admin_level IN (5, 6, 7) THEN i.area_km2 BETWEEN e.km2 * 0.1 AND e.km2 * 3
           ELSE COALESCE(i.admin_level, 9) >= 8 AND i.area_km2 >= e.km2 * 0.1 END;

CREATE TEMP TABLE owner ON COMMIT DROP AS
SELECT DISTINCT ON (m.area_id) m.*
FROM match m JOIN osm.locations l ON l.id = m.place_id
ORDER BY m.area_id, osm.place_rank(l.place_type), l.population DESC NULLS LAST, l.osm_id;

UPDATE osm.locations l SET canonical_id = o.place_id FROM owner o WHERE l.id = o.area_id;

UPDATE osm.locations l SET boundary_id = o.area_id
FROM (SELECT DISTINCT ON (place_id) place_id, area_id FROM owner
      ORDER BY place_id, CASE WHEN admin_level = 8 THEN 0 WHEN admin_level IN (6, 7) THEN 2 WHEN admin_level = 5 THEN 3 ELSE 1 END,
               area_km2 DESC) o
WHERE l.id = o.place_id;

UPDATE osm.locations l SET boundary_id = l.id
FROM osm.boundaries b WHERE b.location_id = l.id AND l.canonical_id IS NULL;

CREATE TEMP TABLE place ON COMMIT DROP AS
SELECT id, osm.norm(COALESCE(name_en, name)) AS key, geom,
       row_number() OVER (ORDER BY osm.place_rank(place_type), boundary_id IS NULL,
                          population DESC NULLS LAST, osm_id) AS priority
FROM osm.locations WHERE canonical_id IS NULL AND place_type <> 'administrative';
CREATE INDEX ON place (key);
ANALYZE place;

UPDATE osm.locations l SET canonical_id = d.keep
FROM (SELECT DISTINCT ON (a.id) a.id, b.id AS keep
      FROM place a JOIN place b ON b.key = a.key AND b.priority < a.priority
       AND ST_DWithin(a.geom, b.geom, 0.01)
      ORDER BY a.id, b.priority) d
WHERE l.id = d.id;
ANALYZE osm.locations;
WITH RECURSIVE chain AS (
    SELECT l.id, l.canonical_id AS target FROM osm.locations l JOIN osm.locations k ON k.id = l.canonical_id
    WHERE k.canonical_id IS NOT NULL
    UNION ALL
    SELECT c.id, l.canonical_id FROM chain c JOIN osm.locations l ON l.id = c.target
    WHERE l.canonical_id IS NOT NULL)
UPDATE osm.locations l SET canonical_id = c.target
FROM chain c JOIN osm.locations t ON t.id = c.target AND t.canonical_id IS NULL
WHERE l.id = c.id AND l.canonical_id <> c.target;

\echo '  5/6 linking cities to localities'
DELETE FROM osm.city_localities c USING osm.locations l
WHERE l.id = c.city_id AND l.source = :'source';

INSERT INTO osm.city_localities (city_id, locality_id)
SELECT c.id, l.id
FROM osm.locations c
JOIN inside i ON i.area_id = c.boundary_id
JOIN osm.locations l ON l.id = i.location_id
LEFT JOIN osm.boundaries own ON own.location_id = l.boundary_id
WHERE c.place_type IN ('city', 'town') AND c.canonical_id IS NULL AND l.id <> c.id
  AND l.canonical_id IS NULL AND l.place_type NOT IN ('city', 'administrative')
  AND COALESCE(own.area_km2, 0) < i.area_km2;

CREATE TEMP TABLE estimated ON COMMIT DROP AS
SELECT DISTINCT ON (l.id) c.id AS city_id, l.id AS locality_id
FROM (SELECT e.id, e.geom, e.place_type, sqrt(e.km2 / pi()) * 1000 AS radius_m
      FROM expected e JOIN osm.locations x ON x.id = e.id
      WHERE x.boundary_id IS NULL AND x.canonical_id IS NULL) c
JOIN osm.locations l
  ON ST_DWithin(l.geom, c.geom, c.radius_m / 100000)
 AND ST_DistanceSphere(l.geom, c.geom) <= c.radius_m
WHERE l.canonical_id IS NULL AND l.place_type NOT IN ('city', 'town', 'administrative')
  AND NOT EXISTS (SELECT 1 FROM osm.city_localities x WHERE x.locality_id = l.id)
ORDER BY l.id, ST_DistanceSphere(l.geom, c.geom) / c.radius_m;
INSERT INTO osm.city_localities SELECT city_id, locality_id FROM estimated;

\echo '  6/6 building the parent hierarchy'

UPDATE osm.locations l SET parent_id = p.parent_id
FROM (
    SELECT DISTINCT ON (l.id) l.id, a.id AS parent_id
    FROM osm.locations l
    JOIN inside i ON i.location_id = l.id
    JOIN osm.locations area ON area.id = i.area_id
    JOIN osm.locations a ON a.id = COALESCE(area.canonical_id, area.id)
    LEFT JOIN LATERAL (SELECT max(b.area_km2) AS km2 FROM osm.boundaries b
                       WHERE b.location_id IN (l.id, l.boundary_id)) own ON true
    WHERE l.canonical_id IS NULL AND a.id <> l.id
      AND i.area_km2 > COALESCE(own.km2, 0)
      AND (l.place_type NOT IN ('city', 'town') OR i.admin_level <= 7 OR a.place_type IN ('city', 'town'))
    ORDER BY l.id, i.area_km2
) p WHERE l.id = p.id;

UPDATE osm.locations l SET parent_id = e.city_id
FROM estimated e
WHERE l.id = e.locality_id
  AND NOT EXISTS (SELECT 1 FROM osm.locations p WHERE p.id = l.parent_id
                  AND (p.place_type <> 'administrative' OR p.admin_level > 7));

INSERT INTO osm.imports (source, version, locations, boundaries)
SELECT :'source', :'version', count(*), count(b.location_id)
FROM osm.locations l LEFT JOIN osm.boundaries b ON b.location_id = l.id
WHERE l.source = :'source';
COMMIT;

ANALYZE osm.locations;
ANALYZE osm.city_localities;
