package services

import (
	"testing"

	"github.com/mxschmitt/playwright-go"
)

func TestBrowserIsWornAfterEnoughPages(t *testing.T) {
	type fakeBrowser struct {
		playwright.Browser
		id int
	}
	a, b := &fakeBrowser{id: 1}, &fakeBrowser{id: 2}
	var reuse browserReuse
	for page := 1; page <= 2*pagesPerBrowser; page++ {
		if got, want := reuse.worn(a), page%pagesPerBrowser == 0; got != want {
			t.Errorf("page %d: worn = %v, want %v", page, got, want)
		}
	}
	if reuse.worn(b) {
		t.Error("the pages of one browser were counted for another")
	}
}
