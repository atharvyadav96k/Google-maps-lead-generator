WITH RECURSIVE up AS (
    SELECT id, parent_id, 1 AS depth FROM osm.locations WHERE parent_id IS NOT NULL
    UNION ALL
    SELECT up.id, l.parent_id, depth + 1 FROM up JOIN osm.locations l ON l.id = up.parent_id
    WHERE l.parent_id IS NOT NULL AND depth < 20
),
pune AS (
    SELECT id FROM osm.locations
    WHERE name = 'Pune' AND place_type = 'city' AND canonical_id IS NULL
),
checks(description, bad) AS (
    SELECT 'locations were imported', (SELECT count(*) = 0 FROM osm.locations)::int
    UNION ALL
    SELECT 'boundaries were imported', (EXISTS (SELECT 1 FROM osm.imports)
        AND NOT EXISTS (SELECT 1 FROM osm.boundaries))::int
    UNION ALL
    SELECT 'every location has a name and valid coordinates', count(*) FROM osm.locations
    WHERE btrim(name) = '' OR latitude NOT BETWEEN -90 AND 90 OR longitude NOT BETWEEN -180 AND 180
    UNION ALL
    SELECT 'all boundary geometries are valid', count(*) FROM osm.boundaries WHERE NOT ST_IsValid(geom)
    UNION ALL
    SELECT 'the parent hierarchy has no loops', count(*) FROM up WHERE depth >= 20
    UNION ALL
    SELECT 'parents are never duplicates', count(*)
    FROM osm.locations l JOIN osm.locations p ON p.id = l.parent_id WHERE p.canonical_id IS NOT NULL
    UNION ALL
    SELECT 'duplicates point at a kept location', count(*)
    FROM osm.locations l JOIN osm.locations k ON k.id = l.canonical_id WHERE k.canonical_id IS NOT NULL
    UNION ALL
    SELECT 'city localities are not duplicates', count(*)
    FROM osm.city_localities c JOIN osm.locations l ON l.id = c.locality_id WHERE l.canonical_id IS NOT NULL
    UNION ALL
    SELECT 'city localities lie inside the city boundary', count(*)
    FROM osm.city_localities c
    JOIN osm.locations city ON city.id = c.city_id
    JOIN osm.boundaries b ON b.location_id = city.boundary_id
    JOIN osm.locations l ON l.id = c.locality_id
    WHERE NOT ST_Intersects(b.geom, l.geom)
    UNION ALL
    SELECT 'Kothrud is found inside Pune', (EXISTS (SELECT 1 FROM pune) AND NOT EXISTS (
        SELECT 1 FROM osm.city_localities c JOIN osm.locations l ON l.id = c.locality_id
        WHERE c.city_id IN (SELECT id FROM pune) AND l.name = 'Kothrud'))::int
)
SELECT CASE WHEN bad = 0 THEN 'ok' ELSE 'FAIL' END AS result, description, bad AS problems FROM checks;
