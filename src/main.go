package main

import (
	"context"
	"errors"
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

	defaultPages    = "3" // browser pages open at the same time
	maxEmptyBatches = 2   // batches in a row without any result count as being blocked

	// cities.sh acts on these exit codes.
	exitBlocked = 3
	exitStopped = 130
)

func main() {
	// With DATA_DIR the leads go to Excel files there, and nothing is sent to Google Sheets.
	data_dir := os.Getenv("DATA_DIR")
	sheet_url, sheet_token := os.Getenv("SHEET_URL"), os.Getenv("SHEET_TOKEN")
	if data_dir == "" && (sheet_url == "" || sheet_token == "") {
		log.Fatal("Set DATA_DIR to save on this computer, or SHEET_URL and SHEET_TOKEN to send to Google Sheets")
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

	inSheet := 0
	save := func(places []dtos.Place) (int, error) {
		leads := dtos.WebhookRequest{Country: plan.Country, BusinessType: category,
			State: plan.State, City: plan.City, Places: places}
		if data_dir != "" {
			count, total, err := services.SaveLocal(data_dir, leads)
			if err == nil {
				inSheet = total
			}
			return count, err
		}
		leads.Token = sheet_token
		// Not ctx: after Ctrl+C, what was already found is still saved.
		count, err := services.SendToSheet(context.Background(), sheet_url, leads)
		inSheet += count
		return count, err
	}
	if data_dir != "" {
		if _, err := save(nil); err != nil {
			log.Fatal("Cannot save in the data folder: ", err)
		}
	}

	progress_file := os.Getenv("PROGRESS_FILE")
	saveProgress := func(searched int) {
		if progress_file == "" {
			return
		}
		if err := services.SaveProgress(progress_file, searched, len(searches), inSheet); err != nil {
			log.Println("Warning: progress not saved:", err)
		}
	}
	saveProgress(0)

	pages, err := strconv.Atoi(helpers.EnvOr("PAGES", defaultPages))
	if err != nil || pages < 1 {
		log.Fatal("PAGES must be a number from 1 up")
	}

	var unsaved []dtos.Place
	var scrapeErr error
	searched, added, listed, emptyBatches := 0, 0, 0, 0
	scraper := services.NewScraper()

	for batch := range slices.Chunk(searches, batchSize) {
		cfg := dtos.DefaultScrapeConfig(batch...)
		cfg.Concurrency = pages
		cfg.Timeout = time.Duration(len(batch)) * timeoutPerQuery
		result, err := scraper.Scrape(ctx, cfg)
		blocked := errors.Is(err, services.ErrBlocked)
		if err != nil {
			log.Println("Warning:", err)
			if len(result.Places) == 0 && ctx.Err() == nil && !blocked {
				scrapeErr = err
				break
			}
		}
		nearby := plan.Nearby(result.Places)
		leads := services.CleanLeads(nearby, plan.Country)
		unsaved = append(unsaved, leads...)

		count, err := save(unsaved)
		if err != nil {
			log.Println("Warning: not saved, will retry:", err)
		} else {
			added += count
			unsaved = nil
		}

		if blocked {
			scrapeErr = services.ErrBlocked
			break
		}
		if ctx.Err() != nil {
			break
		}

		searched += len(batch)
		saveProgress(searched)
		listed += result.Listed
		if result.Empty() {
			emptyBatches++
		} else {
			emptyBatches = 0
		}
		if emptyBatches == maxEmptyBatches || (searched == len(searches) && listed == 0) {
			scrapeErr = fmt.Errorf("%w, or there are no such places: the last searches showed nothing", services.ErrBlocked)
			break
		}

		fmt.Printf("%s Areas searched: %d of %d, new places: %d (left out: %d outside the city, %d without phone or email), already seen: %d, added in the sheet so far: %d\n",
			label, searched, len(searches), len(result.Places), len(result.Places)-len(nearby), len(nearby)-len(leads),
			result.Listed-result.New, added)
	}

	for attempt := 1; len(unsaved) > 0; attempt++ {
		time.Sleep(5 * time.Second)
		count, err := save(unsaved)
		if err == nil {
			added += count
			break
		}
		log.Println("Warning: retry failed:", err)
		if attempt == 3 {
			log.Fatalf("%d places could not be saved to the sheet", len(unsaved))
		}
	}

	saveProgress(searched)

	switch {
	case errors.Is(scrapeErr, services.ErrBlocked):
		fmt.Printf("%s BLOCKED after %d of %d areas: %v. Places added in the sheet: %d. Wait several hours before trying again.\n",
			label, searched, len(searches), scrapeErr, added)
		os.Exit(exitBlocked)
	case scrapeErr != nil:
		log.Fatalf("Stopped after %d of %d areas: %v", searched, len(searches), scrapeErr)
	case searched < len(searches):
		fmt.Println(label, "Stopped early. Places added in the sheet:", added)
		os.Exit(exitStopped)
	}
	fmt.Println(label, "Finished. Places added in the sheet:", added)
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
