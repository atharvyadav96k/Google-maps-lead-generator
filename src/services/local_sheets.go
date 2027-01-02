package services

import (
	"cmp"
	"errors"
	"fmt"
	"google-maps-lead-generator/dtos"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/xuri/excelize/v2"
)

type sheetColumn struct {
	title string
	width float64
	value func(dtos.Place) any
}

var sheetColumns = []sheetColumn{
	{"Name", 34, func(p dtos.Place) any { return p.Name }},
	{"Lead Type", 20, func(p dtos.Place) any { return p.LeadType }},
	{"Phone", 18, func(p dtos.Place) any { return p.Phone }},
	{"Website", 36, func(p dtos.Place) any { return p.Website }},
	{"Category", 22, func(p dtos.Place) any { return p.Category }},
	{"Rating", 8, func(p dtos.Place) any { return p.Rating }},
	{"Reviews", 9, func(p dtos.Place) any { return p.ReviewCount }},
	{"Street", 34, func(p dtos.Place) any { return p.Street }},
	{"City", 18, func(p dtos.Place) any { return p.City }},
	{"State", 18, func(p dtos.Place) any { return p.State }},
	{"Postal Code", 12, func(p dtos.Place) any { return p.PostalCode }},
	{"Maps Link", 30, func(p dtos.Place) any { return p.MapsLink }},
	{placeIDTitle, 30, func(p dtos.Place) any { return p.PlaceID }},
	{"Date", 12, func(dtos.Place) any { return time.Now().Format(time.DateOnly) }},
}

const placeIDTitle = "Place ID"

// SaveLocal adds the leads to <dir>/<country>/<business type>/<state>.xlsx in the city's tab.
// It returns how many were new and how many the tab holds now.
func SaveLocal(dir string, leads dtos.WebhookRequest) (added, total int, err error) {
	folder := filepath.Join(dir, fileName(leads.Country), fileName(leads.BusinessType))
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return 0, 0, err
	}
	state := fileName(cmp.Or(leads.State, "No state"))
	path := filepath.Join(folder, state+".xlsx")

	unlock, err := lockFile(filepath.Join(folder, "."+state+".lock"))
	if err != nil {
		return 0, 0, err
	}
	defer unlock()

	book, err := excelize.OpenFile(path)
	isNew := errors.Is(err, fs.ErrNotExist)
	if isNew {
		book = excelize.NewFile()
	} else if err != nil {
		return 0, 0, fmt.Errorf("open %s: %w", path, err)
	}
	defer book.Close()

	tab := tabName(leads.City)
	if isNew {
		err = book.SetSheetName(book.GetSheetName(0), tab)
	} else if i, _ := book.GetSheetIndex(tab); i < 0 {
		_, err = book.NewSheet(tab)
	}
	if err != nil {
		return 0, 0, err
	}

	rows, err := book.GetRows(tab)
	if err != nil {
		return 0, 0, err
	}
	if len(rows) == 0 {
		header, err := writeHeader(book, tab)
		if err != nil {
			return 0, 0, err
		}
		rows = [][]string{header}
	}
	idColumn := slices.Index(rows[0], placeIDTitle)
	if idColumn < 0 {
		return 0, 0, fmt.Errorf("the tab %s in %s has no column %q", tab, path, placeIDTitle)
	}
	known := map[string]bool{}
	for _, row := range rows[1:] {
		if idColumn < len(row) {
			known[row[idColumn]] = true
		}
	}

	next := len(rows) + 1
	for _, p := range leads.Places {
		key := cmp.Or(p.PlaceID, p.MapsLink)
		if known[key] {
			continue
		}
		known[key] = true
		p.PlaceID = key
		values := make([]any, len(sheetColumns))
		for i, c := range sheetColumns {
			values[i] = c.value(p)
		}
		if err := book.SetSheetRow(tab, fmt.Sprintf("A%d", next), &values); err != nil {
			return 0, 0, err
		}
		next++
		added++
	}
	total = next - 2
	if added == 0 && !isNew {
		return 0, total, nil
	}

	last, _ := excelize.ColumnNumberToName(len(sheetColumns))
	if err := book.AutoFilter(tab, fmt.Sprintf("A1:%s%d", last, max(next-1, 2)), nil); err != nil {
		return 0, 0, err
	}
	// Written next to the real file first, so a crash never leaves a broken one.
	temp := filepath.Join(folder, "."+state+".tmp.xlsx")
	if err := book.SaveAs(temp); err != nil {
		return 0, 0, err
	}
	return added, total, os.Rename(temp, path)
}

func writeHeader(book *excelize.File, tab string) ([]string, error) {
	var titles []string
	for i, c := range sheetColumns {
		titles = append(titles, c.title)
		letter, _ := excelize.ColumnNumberToName(i + 1)
		if err := book.SetColWidth(tab, letter, letter, c.width); err != nil {
			return nil, err
		}
	}
	bold, err := book.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		return nil, err
	}
	return titles, errors.Join(
		book.SetSheetRow(tab, "A1", &titles),
		book.SetRowStyle(tab, 1, 1, bold),
		book.SetPanes(tab, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}),
	)
}

// lockFile waits until no other scraper is writing the same file.
func lockFile(path string) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

var notInNames = strings.NewReplacer("/", "-", "\\", "-", ":", "-", "*", "-", "?", "-", "[", "(", "]", ")",
	"<", "-", ">", "-", "|", "-", `"`, "'")

func fileName(name string) string {
	return cmp.Or(strings.Trim(notInNames.Replace(name), " ."), "Other")
}

// tabName keeps to Excel's rules: 31 characters, no apostrophe at either end.
func tabName(name string) string {
	name = strings.Trim(fileName(name), "'")
	if letters := []rune(name); len(letters) > 31 {
		name = strings.TrimRight(string(letters[:31]), " '")
	}
	return name
}

// SaveProgress records how far one city is, for "cities.sh status".
func SaveProgress(path string, searched, areas, leads int) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, fmt.Appendf(nil, "%d %d %d\n", searched, areas, leads), 0o644)
}
