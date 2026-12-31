package main

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Location struct {
	ID         int64   `json:"id"`
	OSMType    string  `json:"osm_type"`
	OSMID      int64   `json:"osm_id"`
	Name       string  `json:"name"`
	NameEn     *string `json:"name_en,omitempty"`
	PlaceType  string  `json:"place_type"`
	AdminLevel *int16  `json:"admin_level,omitempty"`
	Latitude   float64 `json:"latitude"`
	Longitude  float64 `json:"longitude"`
	ParentID   *int64  `json:"parent_id,omitempty"`
	ParentName *string `json:"parent_name,omitempty"`
}

type City struct {
	Location
	AreaSource    string  `json:"area_source"`
	BoundaryName  *string `json:"boundary_name"`
	BoundaryLevel *int16  `json:"boundary_admin_level"`
}

type Page struct {
	Limit  int
	Offset int
}

type Store struct {
	db *pgxpool.Pool
}

var errNotFound = errors.New("not found")

const locationColumns = `
	l.id, l.osm_type, l.osm_id, l.name, l.name_en, l.place_type, l.admin_level,
	l.latitude, l.longitude, l.parent_id, p.name AS parent_name`

const byImportance = `osm.place_rank(l.place_type), l.population DESC NULLS LAST, l.name, l.id`

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`, `|`, ` `)

func (s *Store) Search(ctx context.Context, q string, types []string, page Page) ([]Location, int, error) {
	const from = `
		FROM osm.locations l
		LEFT JOIN osm.locations p ON p.id = l.parent_id
		CROSS JOIN (SELECT osm.norm($1) AS q) n
		WHERE l.canonical_id IS NULL
		  AND l.search_text LIKE '%' || n.q || '%'
		  AND ($2::text[] IS NULL OR l.place_type = ANY($2))`
	const order = `
		ORDER BY CASE WHEN l.search_text LIKE '%|' || n.q || '|%' THEN 0
		              WHEN l.search_text LIKE '%|' || n.q || '%'  THEN 1
		              ELSE 2 END, ` + byImportance
	return s.list(ctx, from, order, page, likeEscaper.Replace(q), types)
}

func (s *Store) Children(ctx context.Context, parentID int64, types []string, page Page) ([]Location, int, error) {
	const from = `
		FROM osm.locations l
		JOIN osm.locations p ON p.id = l.parent_id
		WHERE l.parent_id = $1 AND l.canonical_id IS NULL
		  AND ($2::text[] IS NULL OR l.place_type = ANY($2))`
	return s.list(ctx, from, " ORDER BY "+byImportance, page, parentID, types)
}

func (s *Store) Localities(ctx context.Context, cityID int64, types []string, page Page) ([]Location, int, error) {
	const from = `
		FROM osm.city_localities c
		JOIN osm.locations l ON l.id = c.locality_id
		LEFT JOIN osm.locations p ON p.id = l.parent_id
		WHERE c.city_id = $1
		  AND ($2::text[] IS NULL OR l.place_type = ANY($2))`
	return s.list(ctx, from, " ORDER BY "+byImportance, page, cityID, types)
}

func (s *Store) list(ctx context.Context, from, order string, page Page, args ...any) ([]Location, int, error) {
	var total int
	if err := s.db.QueryRow(ctx, "SELECT count(*) "+from, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(ctx, "SELECT "+locationColumns+from+order+" LIMIT $3 OFFSET $4",
		append(args, page.Limit, page.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	locations, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Location])
	return locations, total, err
}

func (s *Store) Location(ctx context.Context, id int64) (Location, error) {
	rows, err := s.db.Query(ctx, "SELECT "+locationColumns+`
		FROM osm.locations l LEFT JOIN osm.locations p ON p.id = l.parent_id
		WHERE l.id = $1`, id)
	if err != nil {
		return Location{}, err
	}
	loc, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Location])
	if errors.Is(err, pgx.ErrNoRows) {
		return loc, errNotFound
	}
	return loc, err
}

func (s *Store) Cities(ctx context.Context, name string, id int64) ([]City, error) {
	rows, err := s.db.Query(ctx, "SELECT "+locationColumns+`,
			b.name AS boundary_name, b.admin_level AS boundary_level
		FROM osm.locations l
		LEFT JOIN osm.locations p ON p.id = l.parent_id
		LEFT JOIN osm.locations b ON b.id = l.boundary_id
		WHERE l.canonical_id IS NULL AND l.place_type IN ('city', 'town')
		  AND CASE WHEN $2::bigint <> 0 THEN l.id = $2
		      ELSE l.search_text LIKE '%|' || osm.norm($1) || '|%' END
		ORDER BY osm.place_rank(l.place_type), l.population DESC NULLS LAST,
		         (l.boundary_id IS NULL), l.id
		LIMIT 10`, likeEscaper.Replace(name), id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (City, error) {
		var c City
		err := row.Scan(&c.ID, &c.OSMType, &c.OSMID, &c.Name, &c.NameEn, &c.PlaceType,
			&c.AdminLevel, &c.Latitude, &c.Longitude, &c.ParentID, &c.ParentName,
			&c.BoundaryName, &c.BoundaryLevel)
		c.AreaSource = "osm_boundary"
		if c.BoundaryName == nil {
			c.AreaSource = "estimated_radius"
		}
		return c, err
	})
}
