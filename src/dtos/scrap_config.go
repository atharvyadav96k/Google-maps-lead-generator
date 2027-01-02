package dtos

import "time"

type ScrapeConfig struct {
	Searches     []Search
	Language     string
	Depth        int // how far to scroll the result list (higher = more places)
	ExtractEmail bool
	Concurrency  int // how many jobs run at the same time
	Timeout      time.Duration
}

func DefaultScrapeConfig(searches ...Search) ScrapeConfig {
	return ScrapeConfig{
		Searches:     searches,
		Language:     "en",
		Depth:        10,
		ExtractEmail: true,
		Concurrency:  2,
		Timeout:      5 * time.Minute,
	}
}
