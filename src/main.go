package main

import (
	"context"
	"fmt"
	"google-maps-lead-generator/dtos"
	"google-maps-lead-generator/services"
	"log"
)

var sheet_url = "https://script.google.com/macros/s/AKfycbxrbbRQ-FPgD3YM1M0G3s6tg_gd3b6O_9Y1Cumyvl15JLZHE8210wTPZpLgpREmu3sv/exec"
var sheet_token = "IeaTmS9VDuQXZMt181ju7ZRdsqOLi5kTasf9QizY3sUqMx0gXhIhHC8HXhLtoOKgwTl"

func main() {
	cfg := dtos.DefaultScrapeConfig("Cafe in baner")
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
