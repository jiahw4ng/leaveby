// Command ltasnapshot refreshes the public transport data embedded in the
// binary. In internal/transitdata:
//
//   - bus_stops.csv: every bus stop (DataMall API, BusStops)
//   - bus_routes.csv: every bus service's stops in order (DataMall API,
//     BusRoutes)
//   - stations.csv: every MRT and LRT station code (DataMall static dataset
//     "Train Station Codes and Chinese Names", a spreadsheet, plus the open
//     stations it lacks; see extraStations)
//
// In internal/fares:
//
//   - bus_services.csv: each bus service's category, trunk, feeder, express
//     or City Direct (DataMall API, BusServices)
//   - fares.csv: card fares by distance band and fare type (data.gov.sg)
//   - holidays.csv: public holidays (data.gov.sg), for the morning rail
//     discounts
//
// Run it when LTA changes bus routes (every few weeks), a station opens,
// fares change (once a year, in December) or next year's holidays are out,
// then review the diff and commit it:
//
//	make lta-data
//
// It needs LTA_ACCOUNT_KEY, from the environment or .env. A file is only
// replaced when the new data looks complete (see writeCSV): LTA's static
// BusStops.zip, for one, holds a 4-stop sample, not the dataset.
//
// The files: bus.go and stations.go fetch LTA's data, fares.go and
// holidays.go data.gov.sg's (through datagov.go), and main.go writes it all.
package main

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jiahw4ng/leaveby/internal/dotenv"
)

// Where the snapshots go, relative to the repository root.
const (
	transitDir = "internal/transitdata/data"
	faresDir   = "internal/fares/data"
)

// snapshotPerm makes the snapshots readable like any checked-in file.
const snapshotPerm = 0o644

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "ltasnapshot:", err)
		os.Exit(1)
	}
}

func run() error {
	if err := dotenv.Load(".env"); err != nil {
		return err
	}
	key := os.Getenv("LTA_ACCOUNT_KEY")
	if key == "" {
		return errors.New("LTA_ACCOUNT_KEY is not set")
	}
	ctx := context.Background()
	for _, snapshot := range snapshots {
		if err := snapshot(ctx, key); err != nil {
			return err
		}
	}
	return nil
}

// snapshot fetches one dataset and writes it. key is the DataMall
// AccountKey; the static files and data.gov.sg need none.
type snapshot func(ctx context.Context, key string) error

var snapshots = []snapshot{
	snapshotBusStops, snapshotBusRoutes, snapshotStations, // internal/transitdata
	snapshotBusServices, snapshotFares, snapshotHolidays, // internal/fares
}

// writeCSV replaces dir/name with header and rows, writing a temporary
// file first so a failure never leaves a half-written snapshot. It refuses
// fewer than minRows rows: far fewer than last time means a broken answer,
// not a smaller network.
func writeCSV[T any](dir, name string, header []string, rows []T, minRows int, record func(T) []string) error {
	if len(rows) < minRows {
		return fmt.Errorf("%s: only %d records, expected at least %d; not replaced", name, len(rows), minRows)
	}
	tmp, err := os.CreateTemp(dir, name+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // fails harmlessly once renamed
	if err := writeRecords(tmp, header, rows, record); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), snapshotPerm); err != nil {
		return err
	}
	path := filepath.Join(dir, name)
	fmt.Printf("%s: %d records\n", path, len(rows))
	return os.Rename(tmp.Name(), path)
}

// writeRecords writes the CSV and closes f.
func writeRecords[T any](f *os.File, header []string, rows []T, record func(T) []string) error {
	w := csv.NewWriter(f)
	_ = w.Write(header) // write errors are reported by w.Error
	for _, r := range rows {
		_ = w.Write(record(r))
	}
	w.Flush()
	return errors.Join(w.Error(), f.Close())
}
