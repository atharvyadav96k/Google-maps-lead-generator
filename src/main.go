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
	"strconv"
	"syscall"
	"time"
)

const (
	batchSize       = 5 // areas searched between saves to the sheet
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

	plan, err := planSearches(context.Background(), category, city)
	if err != nil {
		log.Fatal(err)
	}
	searches := plan.Searches
	if len(searches) == 0 {
		log.Fatal("No areas to search in ", city)
	}
	label := "[" + plan.Label + " | " + category + "]"
	fmt.Println(label, "Areas to search:", len(searches))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	save := func(places []dtos.Place) (int, error) {
		// Not ctx: after Ctrl+C, what was already found is still saved.
		return services.SendToSheet(context.Background(), sheet_url, dtos.WebhookRequest{
			Token: sheet_token, Country: plan.Country, BusinessType: category,
			State: plan.State, City: plan.City, Places: places})
	}

	var unsaved []dtos.Place
	var scrapeErr error
	searched, added := 0, 0

	for batch := range slices.Chunk(searches, batchSize) {
		cfg := dtos.DefaultScrapeConfig(batch...)
		cfg.Timeout = time.Duration(len(batch)) * timeoutPerQuery
		places, err := services.ScrapeGoogleMaps(ctx, cfg)
		if err != nil {
			log.Println("Warning:", err)
			if len(places) == 0 && ctx.Err() == nil {
				scrapeErr = err
				break
			}
		}
		found := len(places)
		places = plan.Nearby(places)
		nearby := len(places)
		places = services.CleanLeads(places, plan.Country)
		unsaved = append(unsaved, places...)

		count, err := save(unsaved)
		if err != nil {
			log.Println("Warning: not saved, will retry:", err)
		} else {
			added += count
			unsaved = nil
		}

		if ctx.Err() != nil {
			fmt.Println(label, "Stopped early. Places added in the sheet:", added)
			break
		}
		searched += len(batch)
		fmt.Printf("%s Areas searched: %d of %d, places found: %d (left out: %d outside the city, %d without phone or email), added in the sheet so far: %d\n",
			label, searched, len(searches), found, found-nearby, nearby-len(places), added)
	}

	for attempt := 1; len(unsaved) > 0; attempt++ {
		time.Sleep(5 * time.Second)
		count, err := save(unsaved)
		if err == nil {
			fmt.Println(label, "Saved on retry. Places added in the sheet:", added+count)
			break
		}
		log.Println("Warning: retry failed:", err)
		if attempt == 3 {
			log.Fatalf("%d places could not be saved to the sheet", len(unsaved))
		}
	}

	if scrapeErr != nil {
		log.Fatalf("Stopped after %d of %d areas: %v", searched, len(searches), scrapeErr)
	}
	if searched == len(searches) {
		fmt.Println(label, "Finished. Places added in the sheet:", added)
	}
}

// planSearches uses the country data built into the image, or the location API when there is none.
func planSearches(ctx context.Context, category, cityName string) (dtos.SearchPlan, error) {
	path := os.Getenv("COUNTRY_DATA")
	if path == "" {
		localities, err := services.DiscoverLocalities(ctx, cityName)
		plan := dtos.SearchPlan{Label: cityName, City: cityName,
			Country: helpers.EnvOr("COUNTRY", "India"), State: os.Getenv("STATE")}
		for _, l := range localities {
			plan.Searches = append(plan.Searches, dtos.Search{Query: fmt.Sprintf("%s in %s, %s", category, l.Name, cityName)})
		}
		return plan, err
	}

	data, err := services.OpenCountryData(path)
	if err != nil {
		return dtos.SearchPlan{}, err
	}
	defer data.Close()

	city, err := chooseCity(ctx, data, cityName)
	if err != nil {
		return dtos.SearchPlan{}, err
	}
	return data.Plan(ctx, category, city)
}

func chooseCity(ctx context.Context, data *services.CountryData, name string) (dtos.City, error) {
	cities, err := data.FindCities(ctx, name, os.Getenv("STATE"))
	if err != nil {
		return dtos.City{}, err
	}
	if len(cities) == 0 { // the map may not know this city's state
		all, err := data.FindCities(ctx, name, "")
		if err != nil {
			return dtos.City{}, err
		}
		cities = slices.DeleteFunc(all, func(c dtos.City) bool { return c.State != "" })
		for i := range cities {
			cities[i].State = data.StateName(ctx, os.Getenv("STATE"))
		}
		if len(cities) > 0 {
			fmt.Printf("Note: the map does not say which state %s is in; using %s\n", cities[0].Name, cities[0].State)
		}
	}
	if len(cities) == 0 {
		return dtos.City{}, fmt.Errorf("no city or town called %q in the map of %s (state: %q)", name, data.Country, os.Getenv("STATE"))
	}

	// Within one state the most important match is used.
	var choices []dtos.City
	for _, c := range cities {
		if !slices.ContainsFunc(choices, func(o dtos.City) bool { return o.State == c.State }) {
			choices = append(choices, c)
		}
	}
	if len(choices) == 1 {
		if len(cities) > 1 {
			fmt.Printf("Note: %d places are called %s; using the one with population %d\n",
				len(cities), choices[0], choices[0].Population)
		}
		return choices[0], nil
	}

	fmt.Printf("%q is in more than one state:\n", name)
	for i, c := range choices {
		fmt.Printf("  %d. %s (population %d, %d areas)\n", i+1, c, c.Population, c.Areas)
	}
	answer, err := helpers.Ask("Number of the right one: ")
	if err != nil {
		return dtos.City{}, fmt.Errorf("set STATE to choose one: %w", err)
	}
	n, err := strconv.Atoi(answer)
	if err != nil || n < 1 || n > len(choices) {
		return dtos.City{}, fmt.Errorf("%q is not a number from 1 to %d", answer, len(choices))
	}
	return choices[n-1], nil
}
