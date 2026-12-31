package main

import (
	"context"
	"fmt"
	"google-maps-lead-generator/dtos"
	"google-maps-lead-generator/services"
	"log"
	"time"
)

const (
	category        = "Cafe"
	city            = "Pune"
	timeoutPerQuery = 2 * time.Minute
)

var sheet_url = "https://script.google.com/macros/s/AKfycbxrbbRQ-FPgD3YM1M0G3s6tg_gd3b6O_9Y1Cumyvl15JLZHE8210wTPZpLgpREmu3sv/exec"
var sheet_token = "IeaTmS9VDuQXZMt181ju7ZRdsqOLi5kTasf9QizY3sUqMx0gXhIhHC8HXhLtoOKgwTl"

func main() {
	localities, err := services.DiscoverLocalities(context.Background(), city)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("Localities found in", city+":", len(localities))

	if len(localities) == 0 {
		log.Fatal("No localities to search in ", city)
	}

	queries := make([]string, 0, len(localities))
	for _, l := range localities {
		queries = append(queries, fmt.Sprintf("%s in %s, %s", category, l.Name, city))
	}

	cfg := dtos.DefaultScrapeConfig(queries...)
	cfg.Timeout = time.Duration(len(queries)) * timeoutPerQuery
	places, err := services.ScrapeGoogleMaps(context.Background(), cfg)
	if err != nil {
		log.Println("Warning:", err)
	}

	countOfPlacesAdded, err := services.SendToSheet(context.Background(), sheet_url, sheet_token, places)
	if err != nil {
		log.Println("Warning: ", err)
	}
	fmt.Println("------------------------------------------------------------------------------------------------------")
	fmt.Println("-------------------------------------- Saving Data ---------------------------------------------------")
	fmt.Println("------------------------------------------------------------------------------------------------------")
	fmt.Println("Places added in the sheet: ", countOfPlacesAdded)
}
