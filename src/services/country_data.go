package services

import (
	"context"
	"database/sql"
	"fmt"
	"google-maps-lead-generator/dtos"
	"os"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
	_ "modernc.org/sqlite"
)

// CountryData reads the SQLite file that map-service/osm.sh export writes.
type CountryData struct {
	db      *sql.DB
	Country string
}

func OpenCountryData(path string) (*CountryData, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("open country data: %w", err)
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&immutable=1")
	if err != nil {
		return nil, fmt.Errorf("open country data: %w", err)
	}
	data := &CountryData{db: db}
	if err := db.QueryRow("SELECT value FROM info WHERE key = 'country'").Scan(&data.Country); err != nil {
		db.Close()
		return nil, fmt.Errorf("read country data: %w", err)
	}
	return data, nil
}

// Places this far beyond the outermost search area still count as part of the city.
const marginKm = 15

func (d *CountryData) Close() error { return d.db.Close() }

// FindCities returns the cities with this name, most important first. An empty state matches all.
func (d *CountryData) FindCities(ctx context.Context, name, state string) ([]dtos.City, error) {
	rows, err := d.db.QueryContext(ctx, `
		SELECT c.id, c.name, COALESCE(c.state, ''), c.population, c.latitude, c.longitude,
		       (SELECT count(*) FROM areas a WHERE a.city_id = c.id)
		FROM cities c
		WHERE instr(c.names, ?1) > 0 AND (?2 = '||' OR instr(c.state_names, ?2) > 0)
		ORDER BY c.place_rank, c.population DESC, c.id`,
		"|"+normalize(name)+"|", "|"+normalize(state)+"|")
	if err != nil {
		return nil, fmt.Errorf("find city: %w", err)
	}
	defer rows.Close()

	var cities []dtos.City
	for rows.Next() {
		var c dtos.City
		if err := rows.Scan(&c.ID, &c.Name, &c.State, &c.Population, &c.Latitude, &c.Longitude, &c.Areas); err != nil {
			return nil, fmt.Errorf("find city: %w", err)
		}
		cities = append(cities, c)
	}
	return cities, rows.Err()
}

// StateName returns the full name for a state typed as a code or in another case, such as NY.
func (d *CountryData) StateName(ctx context.Context, state string) string {
	var name string
	err := d.db.QueryRowContext(ctx, "SELECT state FROM cities WHERE instr(state_names, ?) > 0 LIMIT 1",
		"|"+normalize(state)+"|").Scan(&name)
	if err != nil {
		return state
	}
	return name
}

// Plan has one search per locality, plus grid points where few localities are mapped.
func (d *CountryData) Plan(ctx context.Context, category string, city dtos.City) (dtos.SearchPlan, error) {
	plan := dtos.SearchPlan{Label: city.String() + ", " + d.Country,
		Country: d.Country, State: city.State, City: city.Name,
		Latitude: city.Latitude, Longitude: city.Longitude, RadiusKm: marginKm}

	rows, err := d.db.QueryContext(ctx,
		"SELECT name, latitude, longitude, zoom FROM areas WHERE city_id = ? ORDER BY position", city.ID)
	if err != nil {
		return plan, fmt.Errorf("list search areas: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var name string
		var lat, lng float64
		var zoom int
		if err := rows.Scan(&name, &lat, &lng, &zoom); err != nil {
			return plan, fmt.Errorf("list search areas: %w", err)
		}
		plan.RadiusKm = max(plan.RadiusKm, marginKm+dtos.DistanceKm(city.Latitude, city.Longitude, lat, lng))
		if zoom > 0 {
			plan.Searches = append(plan.Searches, dtos.Search{
				Query: category, Coordinates: fmt.Sprintf("%f,%f", lat, lng), Zoom: zoom})
			continue
		}
		place := []string{name, city.Name}
		for _, part := range []string{city.State, d.Country} {
			if part != "" {
				place = append(place, part)
			}
		}
		plan.Searches = append(plan.Searches, dtos.Search{Query: category + " in " + strings.Join(place, ", ")})
	}
	return plan, rows.Err()
}

// normalize matches osm.norm in map-service/sql/schema.sql: lower case, no accents.
func normalize(s string) string {
	return strings.ToLower(strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, norm.NFD.String(strings.TrimSpace(s))))
}
