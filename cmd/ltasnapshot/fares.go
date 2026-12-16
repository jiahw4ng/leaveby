package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// PTC's fare tables on data.gov.sg. A fare review publishes new numbers in
// the same datasets.
const (
	railFares    = "d_2ca29f673b89e0cfddbb7c74516fa4d3" // MRT and LRT
	trunkFares   = "d_828dcf144fe4f82c85c53d15a19e920f"
	expressFares = "d_bf2ed06b8fcda382b0f83133b174e07f"
	feederFares  = "d_5c9bcc72089fb094f654ebf10854feda"

	// minFareBands: fewer distance bands than this is a broken answer (39 on
	// 16 Dec 2026).
	minFareBands = 30
	// preDiscountCents is the morning pre-peak rail discount, at most.
	preDiscountCents = 50
	// railEarlyTimes starts the rail table's applicable_time for its
	// pre-peak band, "Before 7.45am (Weekdays excluding public holidays)".
	railEarlyTimes = "Before 7.45am"
)

// fareType is one of LeaveBy's fare types (users.fare_type), with how
// data.gov.sg names it: the bus tables' column prefix, and the start of the
// rail table's fare_type, lower case.
type fareType struct{ name, busColumn, railName string }

var fareTypes = []fareType{
	{"adult", "adult", "adult"},
	{"student", "student", "student"},
	{"senior", "senior_citizen", "senior citizen"},
	{"workfare", "workfare_transport_concession", "workfare"},
	{"disability", "persons_with_disabilities", "persons with"}, // the rail table says "diabilities"
}

// cardFare reads this fare type's card fare from a bus table row.
func (ft fareType) cardFare(r record) string { return r[ft.busColumn+"_card_fare_per_ride"] }

// fareRow is one row of fares.csv: the card fares, in fareTypes order, of a
// table's distances up to uptoKm ("" for the last band, and for the feeder
// flat fare).
type fareRow struct {
	table, uptoKm string
	cents         []string
}

func (r fareRow) record() []string { return append([]string{r.table, r.uptoKm}, r.cents...) }

// snapshotFares writes the basic (trunk bus, MRT and LRT), express and
// feeder card fares.
//
// fares.csv holds only the trunk bus table for basic fares. The rail table
// must equal it at "All other timings", and its "Before 7.45am" band must
// be the pre-peak discount (up to 50 cents) taken off, which internal/fares
// applies to the rail part of a journey. If either stops holding, the
// snapshot fails rather than embed fares the calculation gets wrong.
func snapshotFares(ctx context.Context, _ string) error {
	trunk, err := distanceTable(ctx, trunkFares)
	if err != nil {
		return err
	}
	express, err := distanceTable(ctx, expressFares)
	if err != nil {
		return err
	}
	if err := checkRailMatchesTrunk(ctx, trunk); err != nil {
		return err
	}
	feeder, err := feederFare(ctx)
	if err != nil {
		return err
	}

	rows := slices.Concat(inTable("basic", trunk), inTable("express", express), []fareRow{feeder})
	if err := checkCents(rows); err != nil {
		return err
	}
	header := []string{"table", "upto_km"}
	for _, ft := range fareTypes {
		header = append(header, ft.name)
	}
	return writeCSV(faresDir, "fares.csv", header, rows, 2*minFareBands+1, fareRow.record)
}

func inTable(table string, rows []fareRow) []fareRow {
	for i := range rows {
		rows[i].table = table
	}
	return rows
}

// distanceTable reads a bus table with one row per distance band.
func distanceTable(ctx context.Context, dataset string) ([]fareRow, error) {
	recs, err := dataGov(ctx, dataset)
	if err != nil {
		return nil, err
	}
	rows := make([]fareRow, len(recs))
	for i, r := range recs {
		upto, err := bandUpto(r["distance"])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", dataset, err)
		}
		rows[i] = fareRow{uptoKm: upto}
		for _, ft := range fareTypes {
			rows[i].cents = append(rows[i].cents, ft.cardFare(r))
		}
	}
	return rows, nil
}

func feederFare(ctx context.Context) (fareRow, error) {
	recs, err := dataGov(ctx, feederFares)
	if err != nil {
		return fareRow{}, err
	}
	if len(recs) != 1 {
		return fareRow{}, fmt.Errorf("feeder fares: %d rows, expected 1", len(recs))
	}
	flat := fareRow{table: "feeder"}
	for _, ft := range fareTypes {
		flat.cents = append(flat.cents, ft.cardFare(recs[0]))
	}
	return flat, nil
}

// checkCents checks every fare is a whole number of cents.
func checkCents(rows []fareRow) error {
	for _, r := range rows {
		for _, c := range r.cents {
			if _, err := strconv.Atoi(c); err != nil {
				return fmt.Errorf("%s fares: bad fare %q", r.table, c)
			}
		}
	}
	return nil
}

// bandUpto reads a band's upper bound: "Up to 3.2 km" and "3.3 km - 4.2 km"
// give 3.2 and 4.2; "Over 40.2 km" gives "".
func bandUpto(s string) (string, error) {
	f := strings.Fields(s)
	switch {
	case len(f) == 4 && f[0] == "Up" && f[1] == "to":
		return f[2], nil
	case len(f) == 5 && f[2] == "-":
		return f[3], nil
	case len(f) == 3 && f[0] == "Over":
		return "", nil
	}
	return "", fmt.Errorf("unknown distance band %q", s)
}

// railKey is one fare type's fare for one distance band.
type railKey struct{ fareType, uptoKm string }

// checkRailMatchesTrunk checks the rail table against the trunk bus table
// (see snapshotFares).
func checkRailMatchesTrunk(ctx context.Context, trunk []fareRow) error {
	normal, early, err := railTable(ctx)
	if err != nil {
		return err
	}
	if want := len(trunk) * len(fareTypes); len(normal) != want {
		return fmt.Errorf("rail fares: %d rows at all other timings, expected %d", len(normal), want)
	}
	for _, row := range trunk {
		for i, ft := range fareTypes {
			k := railKey{ft.name, row.uptoKm}
			if normal[k] != row.cents[i] {
				return fmt.Errorf("rail fare %s up to %q km is %s cents, trunk bus %s: rail fares now differ from bus fares, so internal/fares needs a rail table",
					ft.name, row.uptoKm, normal[k], row.cents[i])
			}
			if want := afterPreDiscount(normal[k]); early[k] != want {
				return fmt.Errorf("rail fare %s up to %q km before 7.45am is %s cents, expected %s: the pre-peak discount changed, update internal/fares",
					ft.name, row.uptoKm, early[k], want)
			}
		}
	}
	return nil
}

// railTable reads the rail table's fares at all other timings and before
// 7.45am.
func railTable(ctx context.Context) (normal, early map[railKey]string, err error) {
	recs, err := dataGov(ctx, railFares)
	if err != nil {
		return nil, nil, err
	}
	normal, early = map[railKey]string{}, map[railKey]string{}
	for _, r := range recs {
		ft, known := railFareType(r["fare_type"])
		upto, err := bandUpto(r["distance"])
		if !known || err != nil {
			return nil, nil, fmt.Errorf("rail fares: unknown row %v", r)
		}
		band := normal
		if strings.HasPrefix(r["applicable_time"], railEarlyTimes) {
			band = early
		}
		band[railKey{ft, upto}] = r["fare_per_ride"]
	}
	return normal, early, nil
}

// railFareType maps the rail table's fare types ("Adult card fare") to ours.
func railFareType(s string) (string, bool) {
	s = strings.ToLower(s)
	for _, ft := range fareTypes {
		if strings.HasPrefix(s, ft.railName) {
			return ft.name, true
		}
	}
	return "", false
}

// afterPreDiscount is a fare with the pre-peak discount taken off.
func afterPreDiscount(cents string) string {
	n, _ := strconv.Atoi(cents)
	return strconv.Itoa(n - min(n, preDiscountCents))
}
