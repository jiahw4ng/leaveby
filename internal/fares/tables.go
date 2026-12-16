package fares

import (
	"bytes"
	"embed"
	"encoding/csv"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"
)

//go:embed data/fares.csv data/bus_services.csv data/holidays.csv
var files embed.FS

const (
	// metresPerTenthKm converts distances to the bands' unit, 0.1 km.
	metresPerTenthKm = 100
	tenthsPerKm      = 10
	// fareColumnsFrom is where the fare types' columns start in fares.csv,
	// after table and upto_km.
	fareColumnsFrom = 2
)

// toTenthsKm rounds metres to the nearest 0.1 km.
func toTenthsKm(metres float64) int { return int(math.Round(metres / metresPerTenthKm)) }

// table is a distance fare table: cents[fareType][i] for distances up to
// upto[i] tenths of a kilometre. The last band has no upper limit.
type table struct {
	upto  []int
	cents map[string][]int
}

// fare is the fare for a journey of tenths of a kilometre; 0 for none.
func (t table) fare(fareType string, tenths int) int {
	if tenths <= 0 {
		return 0
	}
	i, _ := slices.BinarySearch(t.upto, tenths)
	return t.cents[fareType][i]
}

func (t *table) addBand(uptoKm string, cents []int) error {
	upto := math.MaxInt // the last band
	if uptoKm != "" {
		km, err := strconv.ParseFloat(uptoKm, 64)
		if err != nil {
			return fmt.Errorf("bad distance %q", uptoKm)
		}
		upto = int(math.Round(km * tenthsPerKm))
	}
	t.upto = append(t.upto, upto)
	for i, ft := range FareTypes {
		t.cents[ft] = append(t.cents[ft], cents[i])
	}
	return nil
}

// complete reports whether the bands are in order and end with the
// unlimited one.
func (t table) complete() bool {
	return len(t.upto) > 0 && slices.IsSorted(t.upto) && t.upto[len(t.upto)-1] == math.MaxInt
}

// Load parses the embedded tables.
func Load() (*Calculator, error) {
	c := &Calculator{
		basic:      table{cents: map[string][]int{}},
		express:    table{cents: map[string][]int{}},
		feeder:     map[string]int{},
		categories: map[string]string{},
		holidays:   map[string]bool{},
	}
	if err := c.loadFares(); err != nil {
		return nil, err
	}
	if err := c.loadBusServices(); err != nil {
		return nil, err
	}
	if err := c.loadHolidays(); err != nil {
		return nil, err
	}
	return c, nil
}

// loadFares reads fares.csv: table, upto_km, then one column per fare type.
func (c *Calculator) loadFares() error {
	err := eachRecord("fares.csv", func(r []string) error {
		if len(r) != fareColumnsFrom+len(FareTypes) {
			return fmt.Errorf("want %d columns, got %d", fareColumnsFrom+len(FareTypes), len(r))
		}
		table, uptoKm := r[0], r[1]
		cents, err := atois(r[fareColumnsFrom:])
		if err != nil {
			return err
		}
		switch table {
		case "basic":
			return c.basic.addBand(uptoKm, cents)
		case "express":
			return c.express.addBand(uptoKm, cents)
		case "feeder":
			for i, ft := range FareTypes {
				c.feeder[ft] = cents[i]
			}
			return nil
		default:
			return fmt.Errorf("unknown table %q", table)
		}
	})
	switch {
	case err != nil:
		return err
	case !c.basic.complete() || !c.express.complete():
		return errors.New("fares.csv: bands are not in order or lack the last band")
	case len(c.feeder) == 0:
		return errors.New("fares.csv: no feeder fare")
	}
	return nil
}

// loadBusServices reads bus_services.csv: service, category.
func (c *Calculator) loadBusServices() error {
	return eachRecord("bus_services.csv", func(r []string) error {
		c.categories[r[0]] = r[1]
		return nil
	})
}

// loadHolidays reads holidays.csv: date, name.
func (c *Calculator) loadHolidays() error {
	return eachRecord("holidays.csv", func(r []string) error {
		d, err := time.Parse(time.DateOnly, r[0])
		if err != nil {
			return err
		}
		c.holidays[r[0]] = true
		c.holidaysUntil = max(c.holidaysUntil, d.Year())
		return nil
	})
}

func atois(ss []string) ([]int, error) {
	out := make([]int, len(ss))
	for i, s := range ss {
		n, err := strconv.Atoi(s)
		if err != nil {
			return nil, fmt.Errorf("bad fare %q", s)
		}
		out[i] = n
	}
	return out, nil
}

// eachRecord calls fn for every record of an embedded CSV, header skipped.
func eachRecord(name string, fn func([]string) error) error {
	raw, err := files.ReadFile("data/" + name)
	if err != nil {
		return err
	}
	records, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	for _, r := range records[1:] {
		if err := fn(r); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}
