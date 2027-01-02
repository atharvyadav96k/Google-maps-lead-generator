package services

import (
	"sync"
	"time"

	"github.com/gosom/scrapemate"
	"github.com/mxschmitt/playwright-go"
)

// A browser never gives memory back: after 40 pages it uses over 1 GB instead of 150 MB.
const pagesPerBrowser = 10

// browserReuse closes a browser after pagesPerBrowser pages; the library then opens a new one.
type browserReuse struct {
	mu    sync.Mutex
	pages map[playwright.Browser]int
}

func (r *browserReuse) pageDone(page scrapemate.BrowserPage) {
	p, ok := page.Unwrap().(playwright.Page)
	if !ok {
		return
	}
	browser := p.Context().Browser()
	if browser == nil || !r.worn(browser) {
		return
	}
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		_ = browser.Close()
	}()
	select { // Close can hang when the browser has crashed
	case <-closed:
	case <-time.After(10 * time.Second):
	}
}

func (r *browserReuse) worn(browser playwright.Browser) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pages == nil {
		r.pages = map[playwright.Browser]int{}
	}
	r.pages[browser]++
	if r.pages[browser] < pagesPerBrowser {
		return false
	}
	delete(r.pages, browser)
	return true
}
