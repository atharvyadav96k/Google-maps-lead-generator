package services

import (
	"context"
	"database/sql"
	"google-maps-lead-generator/dtos"
	"path/filepath"
	"slices"
	"testing"
)

func testCountry(t *testing.T) *CountryData {
	t.Helper()
	path := filepath.Join(t.TempDir(), "country.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`
		CREATE TABLE info (key TEXT PRIMARY KEY, value TEXT);
		CREATE TABLE cities (id INTEGER PRIMARY KEY, name TEXT, names TEXT, state TEXT, state_names TEXT,
		                     place_rank INTEGER, population INTEGER, latitude REAL, longitude REAL);
		CREATE TABLE areas (city_id INTEGER, position INTEGER, name TEXT, latitude REAL, longitude REAL, zoom INTEGER);
		INSERT INTO info VALUES ('country', 'United States');
		INSERT INTO cities VALUES
			(1, 'Springfield', '|springfield|', 'Illinois', '|il|illinois|', 1, 114000, 39.8, -89.6),
			(2, 'Springfield', '|springfield|', 'Missouri', '|mo|missouri|', 1, 169000, 37.2, -93.3),
			(3, 'San José', '|san jose|', 'California', '|ca|california|', 1, 1000000, 37.3, -121.9);
		INSERT INTO areas VALUES (1, 1, 'Downtown', 39.8, -89.6, 0), (1, 2, '', 39.825, -89.6, 14);`); err != nil {
		t.Fatal(err)
	}
	data, err := OpenCountryData(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { data.Close() })
	return data
}

func TestFindCities(t *testing.T) {
	data := testCountry(t)
	for _, tt := range []struct {
		name, state string
		want        []int64
	}{
		{"springfield", "", []int64{2, 1}},
		{" Springfield ", "IL", []int64{1}},
		{"Springfield", "missouri", []int64{2}},
		{"Springfield", "Texas", nil},
		{"San Jose", "", []int64{3}},
		{"SAN JOSÉ", "", []int64{3}},
		{"Spring", "", nil},
	} {
		cities, err := data.FindCities(context.Background(), tt.name, tt.state)
		if err != nil {
			t.Fatal(err)
		}
		ok := len(cities) == len(tt.want)
		for i := 0; ok && i < len(cities); i++ {
			ok = cities[i].ID == tt.want[i]
		}
		if !ok {
			t.Errorf("FindCities(%q, %q) = %v, want ids %v", tt.name, tt.state, cities, tt.want)
		}
	}
}

func TestPlan(t *testing.T) {
	plan, err := testCountry(t).Plan(context.Background(), "Gym",
		dtos.City{ID: 1, Name: "Springfield", State: "Illinois", Latitude: 39.8, Longitude: -89.6})
	if err != nil {
		t.Fatal(err)
	}
	want := []dtos.Search{
		{Query: "Gym in Downtown, Springfield, Illinois, United States"},
		{Query: "Gym", Coordinates: "39.825000,-89.600000", Zoom: 14},
	}
	if !slices.Equal(plan.Searches, want) {
		t.Errorf("Searches = %v, want %v", plan.Searches, want)
	}

	places := plan.Nearby([]dtos.Place{
		{Name: "in the city", Latitude: 39.81, Longitude: -89.61},
		{Name: "next town", Latitude: 39.9, Longitude: -89.6},
		{Name: "Pune", Latitude: 18.55, Longitude: 73.78},
		{Name: "no position"},
	})
	var names []string
	for _, p := range places {
		names = append(names, p.Name)
	}
	if !slices.Equal(names, []string{"in the city", "next town", "no position"}) {
		t.Errorf("Nearby kept %v", names)
	}
}
