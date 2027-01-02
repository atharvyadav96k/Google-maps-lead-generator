package dtos

import "math"

// Search is one Google Maps search. Coordinates ("lat,lng") and Zoom are set together or not at all.
type Search struct {
	Query       string
	Coordinates string
	Zoom        int
}

type City struct {
	ID         int64
	Name       string
	State      string
	Population int64
	Latitude   float64
	Longitude  float64
	Areas      int
}

func (c City) String() string {
	if c.State == "" {
		return c.Name
	}
	return c.Name + ", " + c.State
}

// SearchPlan is everything to search for one city. RadiusKm is 0 when the city's position is unknown.
type SearchPlan struct {
	Label     string
	Country   string
	State     string
	City      string
	Searches  []Search
	Latitude  float64
	Longitude float64
	RadiusKm  float64
}

// Nearby drops places far from the city. Google mixes in results from around the
// computer that is searching, such as gyms in Pune when searching California from there.
func (p SearchPlan) Nearby(places []Place) []Place {
	if p.RadiusKm == 0 {
		return places
	}
	nearby := make([]Place, 0, len(places))
	for _, place := range places {
		unknown := place.Latitude == 0 && place.Longitude == 0
		if unknown || DistanceKm(p.Latitude, p.Longitude, place.Latitude, place.Longitude) <= p.RadiusKm {
			nearby = append(nearby, place)
		}
	}
	return nearby
}

func DistanceKm(lat1, lng1, lat2, lng2 float64) float64 {
	const radians = math.Pi / 180
	a := math.Pow(math.Sin((lat2-lat1)*radians/2), 2) +
		math.Cos(lat1*radians)*math.Cos(lat2*radians)*math.Pow(math.Sin((lng2-lng1)*radians/2), 2)
	return 2 * 6371 * math.Asin(math.Min(1, math.Sqrt(a)))
}
