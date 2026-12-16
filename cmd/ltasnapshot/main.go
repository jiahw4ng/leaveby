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
// replaced when the new data looks complete (see minRecords): LTA's static
// BusStops.zip, for one, holds a 4-stop sample, not the dataset.
package main

import (
	"bufio"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Where the snapshots go, relative to the repository root.
const (
	transitDir = "internal/transitdata/data"
	faresDir   = "internal/fares/data"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "ltasnapshot:", err)
		os.Exit(1)
	}
}

func run() error {
	if err := loadEnv(".env"); err != nil {
		return err
	}
	key := os.Getenv("LTA_ACCOUNT_KEY")
	if key == "" {
		return errors.New("LTA_ACCOUNT_KEY is not set")
	}
	ctx := context.Background()
	if err := snapshotBus(ctx, key); err != nil {
		return err
	}
	if err := snapshotStations(ctx); err != nil {
		return err
	}
	if err := snapshotBusServices(ctx, key); err != nil {
		return err
	}
	if err := snapshotFares(ctx); err != nil {
		return err
	}
	return snapshotHolidays(ctx)
}

// writeCSV replaces dir/name with header and rows, writing a temporary
// file first so a failure never leaves a half-written snapshot. It refuses
// fewer than min rows.
func writeCSV[T any](dir, name string, header []string, rows []T, minRows int, record func(T) []string) error {
	if len(rows) < minRows {
		return fmt.Errorf("%s: only %d records, expected at least %d; not replaced", name, len(rows), minRows)
	}
	path := filepath.Join(dir, name)
	f, err := os.CreateTemp(dir, name+".*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	w := csv.NewWriter(f)
	_ = w.Write(header)
	for _, r := range rows {
		_ = w.Write(record(r))
	}
	w.Flush()
	if err := w.Error(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(f.Name(), 0o644); err != nil {
		return err
	}
	fmt.Printf("%s: %d records\n", path, len(rows))
	return os.Rename(f.Name(), path)
}

// loadEnv sets variables from a KEY=VALUE file without overriding ones
// already set.
func loadEnv(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if !ok || strings.HasPrefix(k, "#") {
			continue
		}
		k, v = strings.TrimSpace(strings.TrimPrefix(k, "export ")), strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		if _, set := os.LookupEnv(k); !set {
			os.Setenv(k, v)
		}
	}
	return sc.Err()
}
