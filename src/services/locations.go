package services

import (
	"context"
	"encoding/json"
	"fmt"
	"google-maps-lead-generator/dtos"
	"google-maps-lead-generator/helpers"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const locationPageSize = 1000

var locationAPI = helpers.EnvOr("LOCATION_API", "http://127.0.0.1:8080") + "/api/locations"

func SearchLocation(ctx context.Context, name string) ([]dtos.Location, error) {
	page, err := getLocations(ctx, "/search", url.Values{"q": {name}})
	return page.Locations, err
}

func DiscoverLocalities(ctx context.Context, city string) ([]dtos.Location, error) {
	var all []dtos.Location
	for {
		page, err := getLocations(ctx, "/discover", url.Values{
			"city":   {city},
			"limit":  {strconv.Itoa(locationPageSize)},
			"offset": {strconv.Itoa(len(all))},
		})
		if err != nil {
			return nil, err
		}
		all = append(all, page.Locations...)
		if len(page.Locations) == 0 || len(all) >= page.Total {
			return all, nil
		}
	}
}

func getLocations(ctx context.Context, path string, query url.Values) (dtos.LocationResponse, error) {
	var result dtos.LocationResponse

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, locationAPI+path+"?"+query.Encode(), nil)
	if err != nil {
		return result, fmt.Errorf("create request: %w", err)
	}

	client := &http.Client{Timeout: 15 * time.Second}

	resp, err := client.Do(req)
	if err != nil {
		return result, fmt.Errorf("call location API: %w", err)
	}
	defer resp.Body.Close()

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return result, fmt.Errorf("read location API reply: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return result, fmt.Errorf("location API: %s", result.Error)
	}

	return result, nil
}
