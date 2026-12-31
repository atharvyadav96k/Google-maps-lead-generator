package dtos

type Location struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	PlaceType  string  `json:"place_type"`
	Latitude   float64 `json:"latitude"`
	Longitude  float64 `json:"longitude"`
	ParentName string  `json:"parent_name"`
}

type LocationResponse struct {
	Total     int        `json:"total"`
	Locations []Location `json:"locations"`
	Error     string     `json:"error"`
}
