package dtos

import "github.com/gosom/google-maps-scraper/gmaps"

type Place struct {
	Name        string   `json:"name"`
	Category    string   `json:"category"`
	Address     string   `json:"address"`
	Phone       string   `json:"phone"`
	Website     string   `json:"website"`
	Rating      float64  `json:"rating"`
	ReviewCount int      `json:"review_count"`
	Latitude    float64  `json:"latitude"`
	Longitude   float64  `json:"longitude"`
	MapsLink    string   `json:"maps_link"`
	Emails      []string `json:"emails"`
}

func ToPlace(e *gmaps.Entry) Place {
	return Place{
		Name:        e.Title,
		Category:    e.Category,
		Address:     e.Address,
		Phone:       e.Phone,
		Website:     e.WebSite,
		Rating:      e.ReviewRating,
		ReviewCount: e.ReviewCount,
		Latitude:    e.Latitude,
		Longitude:   e.Longtitude,
		MapsLink:    e.Link,
		Emails:      e.Emails,
	}
}
