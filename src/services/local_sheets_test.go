package services

import (
	"fmt"
	"google-maps-lead-generator/dtos"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestSaveLocal(t *testing.T) {
	dir := t.TempDir()
	save := func(city string, want, wantTotal int, places ...dtos.Place) {
		t.Helper()
		added, total, err := SaveLocal(dir, dtos.WebhookRequest{Country: "United Kingdom", BusinessType: "Cafe",
			State: "Northern Ireland", City: city, Places: places})
		if err != nil || added != want || total != wantTotal {
			t.Errorf("%s: added %d of %d (%v), want %d of %d", city, added, total, err, want, wantTotal)
		}
	}
	joe := dtos.Place{PlaceID: "a", Name: "Joe", Phone: "+442890000000", Website: "https://facebook.com/joe", LeadType: SocialPage}
	save("Belfast", 0, 0)
	save("Belfast", 1, 1, joe, joe)
	save("Belfast", 1, 2, joe, dtos.Place{PlaceID: "b", Name: "=1+1", Phone: "0289"})
	save("Derry/Londonderry", 1, 1, joe)
	save("Belfast", 0, 2, joe)

	book, err := excelize.OpenFile(filepath.Join(dir, "United Kingdom", "Northern Ireland", "Belfast", "Cafe.xlsx"))
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	files, _ := filepath.Glob(filepath.Join(dir, "United Kingdom", "Northern Ireland", "*", "[^.]*"))
	for i := range files {
		files[i], _ = filepath.Rel(filepath.Join(dir, "United Kingdom", "Northern Ireland"), files[i])
	}
	if !slices.Equal(files, []string{"Belfast/Cafe.xlsx", "Derry-Londonderry/Cafe.xlsx"}) {
		t.Errorf("files = %v", files)
	}
	rows, _ := book.GetRows(book.GetSheetName(0))
	if len(rows) != 3 || !slices.Equal(rows[1][:4], []string{"Joe", SocialPage, "+442890000000", "https://facebook.com/joe"}) {
		t.Fatalf("rows = %v", rows)
	}
	if rows[2][0] != "=1+1" || rows[2][2] != "0289" {
		t.Errorf("text was changed: %v", rows[2])
	}
}

func TestSaveLocalFromTwoScrapers(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	for city := range 4 {
		wg.Go(func() {
			for i := range 5 {
				if _, _, err := SaveLocal(dir, dtos.WebhookRequest{Country: "UK", BusinessType: "Cafe", State: "England",
					City: fmt.Sprint("City ", city), Places: []dtos.Place{{PlaceID: fmt.Sprint(i)}}}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	for city := range 4 {
		_, total, err := SaveLocal(dir, dtos.WebhookRequest{Country: "UK", BusinessType: "Cafe", State: "England", City: fmt.Sprint("City ", city)})
		if err != nil || total != 5 {
			t.Errorf("city %d has %d leads (%v), want 5", city, total, err)
		}
	}
}

func TestFileName(t *testing.T) {
	for name, want := range map[string]string{
		"St. Albans": "St. Albans",
		"A/B [c]":    "A-B (c)",
		"":           "Other",
	} {
		if got := fileName(name); got != want {
			t.Errorf("fileName(%q) = %q, want %q", name, got, want)
		}
	}
}
