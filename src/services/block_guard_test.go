package services

import (
	"context"
	"google-maps-lead-generator/dtos"
	"testing"

	"github.com/gosom/google-maps-scraper/exiter"
	"github.com/gosom/scrapemate"
)

type fakePage struct {
	scrapemate.BrowserPage
	status int
	url    string
	visits int
}

func (p *fakePage) Goto(string, scrapemate.WaitUntilState) (*scrapemate.PageResponse, error) {
	p.visits++
	return &scrapemate.PageResponse{URL: p.url, StatusCode: p.status}, nil
}

func (p *fakePage) URL() string { return p.url }

func (p *fakePage) Unwrap() any { return nil }

func TestBlockPageStopsTheRun(t *testing.T) {
	for name, page := range map[string]*fakePage{
		"status 429":   {status: 429, url: "https://www.google.com/maps/search/Gym"},
		"captcha page": {status: 200, url: "https://www.google.com/sorry/index?continue=maps"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			guard := &blockGuard{stop: stop}
			jobs := NewScraper().buildJobs(dtos.DefaultScrapeConfig(dtos.Search{Query: "Gym"}), exiter.New(), guard)

			if resp := jobs[0].BrowserActions(ctx, page); resp.Error == nil {
				t.Error("the block page was accepted as a result")
			}
			if !guard.blocked.Load() || ctx.Err() == nil {
				t.Error("the run was not stopped")
			}
			jobs[0].BrowserActions(ctx, page)
			if page.visits != 1 {
				t.Errorf("Google was asked %d times, want 1", page.visits)
			}
		})
	}
}

func TestNormalPageIsNotABlock(t *testing.T) {
	guard := &blockGuard{stop: func() { t.Error("stopped") }}
	page := &guardedPage{guard: guard, BrowserPage: &fakePage{status: 200, url: "https://www.google.com/maps/search/Gym"}}
	if _, err := page.Goto("", ""); err != nil || guard.blocked.Load() {
		t.Errorf("err = %v, blocked = %v", err, guard.blocked.Load())
	}
}

func TestSeenPlaces(t *testing.T) {
	const a = "https://www.google.com/maps/place/A/data=!4m7!3m6!1s0x80ec:0x9ba6!8m2!3d34.6?authuser=0&g_ep=1"
	const sameAsA = "https://www.google.com/maps/place/A/data=!4m7!3m6!1s0x80ec:0x9ba6!8m2!3d34.6?authuser=0&g_ep=2"
	const b = "https://www.google.com/maps/place/B/data=!4m7!3m6!1s0x80ec:0x1111!8m2!3d34.6"
	ctx, seen := context.Background(), NewScraper().seen
	add := func(link string, want bool) {
		t.Helper()
		if got := seen.AddIfNotExists(ctx, link); got != want {
			t.Errorf("AddIfNotExists(%s) = %v, want %v", link, got, want)
		}
	}
	seen.startBatch()
	add(a, true)
	add(sameAsA, false)
	seen.keepBatch()

	seen.startBatch()
	add(sameAsA, false)
	add(b, true) // this batch fails, so b is opened again in the next one
	seen.startBatch()
	add(b, true)
	if seen.listed != 1 {
		t.Errorf("listed = %d, want 1", seen.listed)
	}
}
