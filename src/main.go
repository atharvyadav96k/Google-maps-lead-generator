package main

import (
	"context"
	"fmt"
	"google-maps-lead-generator/dtos"
	"google-maps-lead-generator/services"
	"log"
)

func main() {
	cfg := dtos.DefaultScrapeConfig("Cafe in baner", "Gyms in pune")
	places, err := services.ScrapeGoogleMaps(context.Background(), cfg)
	if err != nil {
		log.Println("Warning:", err)
	}
	for _, p := range places {
		fmt.Println("%s | %s | %s | %.1f", p.Name, p.Address, p.Emails)
	}
}
