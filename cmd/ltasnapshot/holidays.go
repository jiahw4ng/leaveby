package main

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	// holidayCollection is data.gov.sg's "Singapore Public Holidays": one
	// dataset per year, plus a combined one. A new year's holidays arrive as
	// a new dataset.
	holidayCollection = "691"
	// minHolidays: 104 holidays from 2020 to 2027 on 16 Dec 2026.
	minHolidays = 50
)

type holiday struct{ date, name string }

// snapshotHolidays writes every public holiday in the collection.
func snapshotHolidays(ctx context.Context, _ string) error {
	all, err := fetchHolidays(ctx)
	if err != nil {
		return err
	}
	if err := writeCSV(faresDir, "holidays.csv", []string{"date", "holiday"}, all, minHolidays, func(h holiday) []string {
		return []string{h.date, h.name}
	}); err != nil {
		return err
	}
	last, _ := time.Parse(time.DateOnly, all[len(all)-1].date) // checked by fetchHolidays
	if last.Year() <= time.Now().Year() {
		fmt.Printf("holidays.csv: only lists holidays up to %d; next year's are not out yet\n", last.Year())
	}
	return nil
}

// fetchHolidays reads every dataset in the collection, by date. The
// datasets overlap, so each date is kept once.
func fetchHolidays(ctx context.Context) ([]holiday, error) {
	ids, err := collectionDatasets(ctx, holidayCollection)
	if err != nil {
		return nil, err
	}
	byDate := map[string]string{}
	for _, id := range ids {
		recs, err := dataGov(ctx, id)
		if err != nil {
			return nil, err
		}
		for _, r := range recs {
			if _, err := time.Parse(time.DateOnly, r["date"]); err != nil {
				return nil, fmt.Errorf("holidays %s: bad date %q", id, r["date"])
			}
			byDate[r["date"]] = strings.ReplaceAll(r["holiday"], "’", "'")
		}
	}
	all := make([]holiday, 0, len(byDate))
	for d, n := range byDate {
		all = append(all, holiday{d, n})
	}
	slices.SortFunc(all, func(a, b holiday) int { return cmp.Compare(a.date, b.date) })
	return all, nil
}
