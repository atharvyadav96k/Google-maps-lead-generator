package main

import (
	"context"
	"fmt"
	"google-maps-lead-generator/dtos"
	"google-maps-lead-generator/helpers"
	"google-maps-lead-generator/services"
	"log"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"
)

const (
	batchSize       = 5 // localities searched between saves to the sheet
	timeoutPerQuery = 2 * time.Minute
)

func main() {
	sheet_url, sheet_token := os.Getenv("SHEET_URL"), os.Getenv("SHEET_TOKEN")
	if sheet_url == "" || sheet_token == "" {
		log.Fatal("SHEET_URL and SHEET_TOKEN are not set; add them to the .env file")
	}

	category, err := helpers.EnvOrAsk("CATEGORY", "What to search for (e.g. Cafe): ")
	if err != nil {
		log.Fatal(err)
	}
	city, err := helpers.EnvOrAsk("CITY", "City (e.g. Pune): ")
	if err != nil {
		log.Fatal(err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	localities, err := services.DiscoverLocalities(ctx, city)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("Localities found in", city+":", len(localities))

	if len(localities) == 0 {
		log.Fatal("No localities to search in ", city)
	}

	var unsaved []dtos.Place
	var scrapeErr error
	searched, added := 0, 0

	for batch := range slices.Chunk(localities, batchSize) {
		queries := make([]string, 0, len(batch))
		for _, l := range batch {
			queries = append(queries, fmt.Sprintf("%s in %s, %s", category, l.Name, city))
		}

		cfg := dtos.DefaultScrapeConfig(queries...)
		cfg.Timeout = time.Duration(len(queries)) * timeoutPerQuery
		places, err := services.ScrapeGoogleMaps(ctx, cfg)
		if err != nil {
			log.Println("Warning:", err)
			if len(places) == 0 && ctx.Err() == nil {
				scrapeErr = err
				break
			}
		}
		unsaved = append(unsaved, places...)

		// Not ctx: after Ctrl+C, what was already found is still saved.
		count, err := services.SendToSheet(context.Background(), sheet_url, sheet_token, unsaved)
		if err != nil {
			log.Println("Warning: not saved, will retry:", err)
		} else {
			added += count
			unsaved = nil
		}

		if ctx.Err() != nil {
			fmt.Println("Stopped early. Places added in the sheet:", added)
			break
		}
		searched += len(batch)
		fmt.Printf("Localities searched: %d of %d, places added in the sheet: %d\n", searched, len(localities), added)
	}

	for attempt := 1; len(unsaved) > 0; attempt++ {
		time.Sleep(5 * time.Second)
		count, err := services.SendToSheet(context.Background(), sheet_url, sheet_token, unsaved)
		if err == nil {
			fmt.Println("Saved on retry. Places added in the sheet:", added+count)
			break
		}
		log.Println("Warning: retry failed:", err)
		if attempt == 3 {
			log.Fatalf("%d places could not be saved to the sheet", len(unsaved))
		}
	}

	if scrapeErr != nil {
		log.Fatalf("Stopped after %d of %d localities: %v", searched, len(localities), scrapeErr)
	}
}
