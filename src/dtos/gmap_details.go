package dtos

import "github.com/gosom/google-maps-scraper/gmaps"

type Place struct {
	PlaceID     string   `json:"place_id"`
	Name        string   `json:"name"`
	Category    string   `json:"category"`
	Phone       string   `json:"phone"`
	Email       string   `json:"email"`
	OtherEmails []string `json:"other_emails"`
	Website     string   `json:"website"`
	LeadType    string   `json:"lead_type"`
	Street      string   `json:"street"`
	City        string   `json:"city"`
	State       string   `json:"state"`
	PostalCode  string   `json:"postal_code"`
	Rating      float64  `json:"rating"`
	ReviewCount int      `json:"review_count"`
	MapsLink    string   `json:"maps_link"`

	// Only used to leave out places far from the city.
	Latitude  float64 `json:"-"`
	Longitude float64 `json:"-"`

	FoundEmails []string `json:"-"`
}

func ToPlace(e *gmaps.Entry) Place {
	place := Place{
		PlaceID:     e.PlaceID,
		Name:        e.Title,
		Category:    e.Category,
		Phone:       e.Phone,
		Website:     e.WebSite,
		Street:      e.CompleteAddress.Street,
		City:        e.CompleteAddress.City,
		State:       e.CompleteAddress.State,
		PostalCode:  e.CompleteAddress.PostalCode,
		Rating:      e.ReviewRating,
		ReviewCount: e.ReviewCount,
		MapsLink:    e.Link,
		Latitude:    e.Latitude,
		Longitude:   e.Longtitude,
		FoundEmails: e.Emails,
	}
	if place.Street == "" && place.City == "" {
		place.Street = e.Address
	}
	return place
}
