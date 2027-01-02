package services

import (
	"context"
	"errors"
	"fmt"
	"google-maps-lead-generator/dtos"

	"github.com/gosom/google-maps-scraper/deduper"
	"github.com/gosom/google-maps-scraper/exiter"
	"github.com/gosom/google-maps-scraper/gmaps"
	"github.com/gosom/scrapemate"
	"github.com/gosom/scrapemate/scrapemateapp"
)

type placeCollector struct {
	places []dtos.Place
}

func (c *placeCollector) Run(_ context.Context, results <-chan scrapemate.Result) error {
	for result := range results {
		entry, ok := result.Data.(*gmaps.Entry)
		if !ok {
			continue
		}

		c.places = append(c.places, dtos.ToPlace(entry))
	}

	return nil
}

func ScrapeGoogleMaps(ctx context.Context, cfg dtos.ScrapeConfig) ([]dtos.Place, error) {
	if len(cfg.Searches) == 0 {
		return nil, errors.New("no search queries given")
	}

	ctx, cancelTimeout := context.WithTimeout(ctx, cfg.Timeout)
	defer cancelTimeout()

	runCtx, stop := context.WithCancel(ctx)
	defer stop()

	monitor := exiter.New()
	monitor.SetSeedCount(len(cfg.Searches))
	monitor.SetCancelFunc(stop)
	go monitor.Run(runCtx)

	collector := &placeCollector{}

	appConfig, err := scrapemateapp.NewConfig(
		[]scrapemate.ResultWriter{collector},
		scrapemateapp.WithConcurrency(cfg.Concurrency),
		scrapemateapp.WithJS(scrapemateapp.DisableImages()),
		scrapemateapp.WithExitOnInactivity(cfg.Timeout),
	)

	if err != nil {
		return nil, fmt.Errorf("create scraper config: %w", err)
	}

	app, err := scrapemateapp.NewScrapeMateApp(appConfig)
	if err != nil {
		return nil, fmt.Errorf("create scraper: %w", err)
	}
	defer app.Close()

	err = app.Start(runCtx, buildJobs(cfg, monitor)...)

	if ctx.Err() != nil {
		return collector.places, fmt.Errorf("scraping stopped early: %w", ctx.Err())
	}

	if err != nil && !errors.Is(err, context.Canceled) {
		return collector.places, fmt.Errorf("run scraper: %w", err)
	}

	return collector.places, nil
}

func buildJobs(cfg dtos.ScrapeConfig, monitor exiter.Exiter) []scrapemate.IJob {
	seen := deduper.New()

	jobs := make([]scrapemate.IJob, 0, len(cfg.Searches))

	for _, search := range cfg.Searches {
		job := gmaps.NewGmapJob(
			"",
			cfg.Language,
			search.Query,
			cfg.Depth,
			cfg.ExtractEmail,
			search.Coordinates,
			search.Zoom,
			gmaps.WithExitMonitor(monitor),
			gmaps.WithDeduper(seen),
		)
		jobs = append(jobs, job)
	}

	return jobs
}
