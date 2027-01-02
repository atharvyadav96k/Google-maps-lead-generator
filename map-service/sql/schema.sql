CREATE EXTENSION IF NOT EXISTS postgis;
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE EXTENSION IF NOT EXISTS unaccent;

CREATE SCHEMA IF NOT EXISTS osm;
COMMENT ON SCHEMA osm IS
    'Map data (c) OpenStreetMap contributors, ODbL 1.0 - https://www.openstreetmap.org/copyright';

CREATE OR REPLACE FUNCTION osm.norm(value text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE AS
$$ SELECT lower(public.unaccent('public.unaccent'::regdictionary, btrim(value))) $$;

CREATE OR REPLACE FUNCTION osm.place_rank(place_type text) RETURNS int
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS
$$ SELECT CASE place_type
     WHEN 'city' THEN 1 WHEN 'town' THEN 2 WHEN 'suburb' THEN 3 WHEN 'village' THEN 4
     WHEN 'quarter' THEN 5 WHEN 'ward' THEN 6 WHEN 'neighbourhood' THEN 7
     WHEN 'hamlet' THEN 8 WHEN 'locality' THEN 9 ELSE 10 END $$;

CREATE TABLE IF NOT EXISTS osm.locations (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    osm_type     text NOT NULL CHECK (osm_type IN ('node', 'way', 'relation')),
    osm_id       bigint NOT NULL,
    name         text NOT NULL,
    name_en      text,
    search_text  text NOT NULL, 
    place_type   text NOT NULL, 
    admin_level  smallint,
    population   bigint,
    latitude     double precision NOT NULL,
    longitude    double precision NOT NULL,
    geom         geometry(Point, 4326) NOT NULL,
    parent_id    bigint REFERENCES osm.locations ON DELETE SET NULL,
    boundary_id  bigint REFERENCES osm.locations ON DELETE SET NULL,
    canonical_id bigint REFERENCES osm.locations ON DELETE SET NULL,
    source       text NOT NULL,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (osm_type, osm_id)
);

ALTER TABLE osm.locations ADD COLUMN IF NOT EXISTS state_fips text;
CREATE INDEX IF NOT EXISTS locations_search_idx    ON osm.locations USING gin (search_text gin_trgm_ops);
CREATE INDEX IF NOT EXISTS locations_geom_idx      ON osm.locations USING gist (geom);
CREATE INDEX IF NOT EXISTS locations_type_idx      ON osm.locations (place_type);
CREATE INDEX IF NOT EXISTS locations_parent_idx    ON osm.locations (parent_id);
CREATE INDEX IF NOT EXISTS locations_boundary_idx  ON osm.locations (boundary_id);
CREATE INDEX IF NOT EXISTS locations_canonical_idx ON osm.locations (canonical_id);

CREATE TABLE IF NOT EXISTS osm.boundaries (
    location_id bigint PRIMARY KEY REFERENCES osm.locations ON DELETE CASCADE,
    admin_level smallint,
    area_km2    double precision NOT NULL,
    geom        geometry(MultiPolygon, 4326) NOT NULL
);
CREATE INDEX IF NOT EXISTS boundaries_geom_idx  ON osm.boundaries USING gist (geom);
CREATE INDEX IF NOT EXISTS boundaries_level_idx ON osm.boundaries (admin_level);

CREATE TABLE IF NOT EXISTS osm.boundary_members (
    boundary_id bigint NOT NULL REFERENCES osm.locations ON DELETE CASCADE,
    member_id   bigint NOT NULL REFERENCES osm.locations ON DELETE CASCADE,
    role        text NOT NULL,
    PRIMARY KEY (boundary_id, member_id, role)
);
CREATE INDEX IF NOT EXISTS boundary_members_member_idx ON osm.boundary_members (member_id);

CREATE TABLE IF NOT EXISTS osm.city_localities (
    city_id     bigint NOT NULL REFERENCES osm.locations ON DELETE CASCADE,
    locality_id bigint NOT NULL REFERENCES osm.locations ON DELETE CASCADE,
    PRIMARY KEY (city_id, locality_id)
);
CREATE INDEX IF NOT EXISTS city_localities_locality_idx ON osm.city_localities (locality_id);

CREATE TABLE IF NOT EXISTS osm.imports (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    source      text NOT NULL,
    version     text NOT NULL,
    locations   bigint NOT NULL,
    boundaries  bigint NOT NULL,
    imported_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNLOGGED TABLE IF NOT EXISTS osm.staging_features (doc jsonb NOT NULL)
    WITH (parallel_workers = 4);
CREATE UNLOGGED TABLE IF NOT EXISTS osm.staging_members (
    boundary_osm_id bigint, role text, member_type text, member_osm_id bigint);
