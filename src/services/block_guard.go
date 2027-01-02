package services

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/gosom/google-maps-scraper/gmaps"
	"github.com/gosom/scrapemate"
)

// ErrBlocked means Google answered with its "unusual traffic" page.
var ErrBlocked = errors.New("google is blocking this computer")

// blockGuard ends the run at the first block page instead of retrying against it.
type blockGuard struct {
	blocked  atomic.Bool
	stop     context.CancelFunc
	browsers browserReuse
}

func (g *blockGuard) wrap(job scrapemate.IJob) scrapemate.IJob {
	return &guardedJob{IJob: job, guard: g}
}

type guardedJob struct {
	scrapemate.IJob
	guard *blockGuard
}

func (j *guardedJob) BrowserActions(ctx context.Context, page scrapemate.BrowserPage) scrapemate.Response {
	defer j.guard.browsers.pageDone(page)
	return j.IJob.BrowserActions(ctx, &guardedPage{BrowserPage: page, guard: j.guard})
}

func (j *guardedJob) Process(ctx context.Context, resp *scrapemate.Response) (any, []scrapemate.IJob, error) {
	data, next, err := j.IJob.Process(ctx, resp)
	for i, job := range next {
		// Email jobs open the business's own website, which may have its own limits.
		if place, ok := job.(*gmaps.PlaceJob); ok {
			next[i] = j.guard.wrap(place)
		}
	}
	return data, next, err
}

type guardedPage struct {
	scrapemate.BrowserPage
	guard *blockGuard
}

func (p *guardedPage) Goto(url string, wait scrapemate.WaitUntilState) (*scrapemate.PageResponse, error) {
	if p.guard.blocked.Load() {
		return nil, ErrBlocked
	}
	resp, err := p.BrowserPage.Goto(url, wait)
	if err != nil {
		return resp, err
	}
	if resp.StatusCode == http.StatusTooManyRequests ||
		strings.Contains(resp.URL, "/sorry/") || strings.Contains(p.BrowserPage.URL(), "/sorry/") {
		p.guard.blocked.Store(true)
		p.guard.stop()
		return nil, ErrBlocked
	}
	return resp, nil
}

// seenPlaces remembers the places opened in earlier batches, so each is opened once per city.
type seenPlaces struct {
	mu     sync.Mutex
	opened map[string]bool
	batch  map[string]bool
	listed int
}

func (s *seenPlaces) startBatch() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.batch, s.listed = map[string]bool{}, 0
}

// keepBatch is not called after a failed batch, whose places may not have been opened.
func (s *seenPlaces) keepBatch() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key := range s.batch {
		s.opened[key] = true
	}
}

// AddIfNotExists is called by the search jobs for every place Google lists.
func (s *seenPlaces) AddIfNotExists(_ context.Context, link string) bool {
	key := placeKey(link)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listed++
	if s.opened[key] || s.batch[key] {
		return false
	}
	s.batch[key] = true
	return true
}

// placeKey is Google's id for the place (0x...:0x...), or the whole link without one.
func placeKey(link string) string {
	if _, rest, ok := strings.Cut(link, "!1s0x"); ok {
		id, _, _ := strings.Cut(rest, "!")
		id, _, _ = strings.Cut(id, "?")
		return id
	}
	return link
}
