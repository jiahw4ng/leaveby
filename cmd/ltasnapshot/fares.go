package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// data.gov.sg datasets. A fare review publishes new numbers in the same
// datasets; a new year's holidays arrive as a new dataset in the collection.
const (
	dataGovURL       = "https://data.gov.sg/api/action/datastore_search"
	collectionURL    = "https://api-production.data.gov.sg/v2/public/api/collections/"
	railFares        = "d_2ca29f673b89e0cfddbb7c74516fa4d3" // MRT and LRT
	trunkFares       = "d_828dcf144fe4f82c85c53d15a19e920f"
	expressFares     = "d_bf2ed06b8fcda382b0f83133b174e07f"
	feederFares      = "d_5c9bcc72089fb094f654ebf10854feda"
	holidayColl      = "691" // Singapore Public Holidays
	minBusServices   = 400   // 16 Dec 2026: 604 services
	minHolidays      = 50    // 16 Dec 2026: 2020 to 2027
	minFareRows      = 61    // 39 bands each for basic and express, plus feeder; fewer is a broken answer
	preDiscountCents = 50    // the morning pre-peak rail discount, at most
)

// fareTypes are LeaveBy's fare types (users.fare_type) with the column
// prefix data.gov.sg uses for each.
var fareTypes = []struct{ name, column string }{
	{"adult", "adult"},
	{"student", "student"},
	{"senior", "senior_citizen"},
	{"workfare", "workfare_transport_concession"},
	{"disability", "persons_with_disabilities"},
}

type busService struct {
	Service  string `json:"ServiceNo"`
	Category string `json:"Category"`
}

// snapshotBusServices writes each service's category. Both directions of a
// service share it.
func snapshotBusServices(ctx context.Context, key string) error {
	all, err := fetchAll[busService](ctx, key, "BusServices")
	if err != nil {
		return err
	}
	slices.SortFunc(all, func(a, b busService) int { return cmp.Compare(a.Service, b.Service) })
	all = slices.CompactFunc(all, func(a, b busService) bool { return a.Service == b.Service })
	return writeCSV(faresDir, "bus_services.csv", []string{"service", "category"}, all, minBusServices, func(s busService) []string {
		return []string{s.Service, s.Category}
	})
}

// fareRow is one row of fares.csv: the card fares, by fare type in
// fareTypes order, for distances up to uptoKm ("" for the last band, and
// for the feeder flat fare).
type fareRow struct {
	table, uptoKm string
	cents         []string
}

// snapshotFares writes the basic (trunk bus, MRT and LRT), express and
// feeder card fares.
//
// fares.csv holds only the trunk bus table for basic fares. The rail table
// must equal it at "All other timings", and its "Before 7.45am" band must
// be the pre-peak discount (up to 50 cents) taken off, which internal/fares
// applies to the rail part of a journey. If either stops holding, the
// snapshot fails rather than embed fares the calculation gets wrong.
func snapshotFares(ctx context.Context) error {
	trunk, err := distanceTable(ctx, trunkFares, func(r record, col string) string { return r[col+"_card_fare_per_ride"] })
	if err != nil {
		return err
	}
	express, err := distanceTable(ctx, expressFares, func(r record, col string) string { return r[col+"_card_fare_per_ride"] })
	if err != nil {
		return err
	}
	if err := checkRail(ctx, trunk); err != nil {
		return err
	}
	feeder, err := dataGov(ctx, feederFares)
	if err != nil {
		return err
	}
	if len(feeder) != 1 {
		return fmt.Errorf("feeder fares: %d rows, expected 1", len(feeder))
	}
	flat := fareRow{table: "feeder"}
	for _, ft := range fareTypes {
		flat.cents = append(flat.cents, feeder[0][ft.column+"_card_fare_per_ride"])
	}

	rows := slices.Concat(withTable("basic", trunk), withTable("express", express), []fareRow{flat})
	for _, r := range rows {
		for _, c := range r.cents {
			if _, err := strconv.Atoi(c); err != nil {
				return fmt.Errorf("%s fares: bad fare %q", r.table, c)
			}
		}
	}
	header := []string{"table", "upto_km"}
	for _, ft := range fareTypes {
		header = append(header, ft.name)
	}
	return writeCSV(faresDir, "fares.csv", header, rows, minFareRows, func(r fareRow) []string {
		return append([]string{r.table, r.uptoKm}, r.cents...)
	})
}

func withTable(table string, rows []fareRow) []fareRow {
	for i := range rows {
		rows[i].table = table
	}
	return rows
}

// distanceTable reads a table with one row per distance band.
func distanceTable(ctx context.Context, dataset string, cell func(r record, col string) string) ([]fareRow, error) {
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
		rows[i].uptoKm = upto
		for _, ft := range fareTypes {
			rows[i].cents = append(rows[i].cents, cell(r, ft.column))
		}
	}
	return rows, nil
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

// checkRail compares the rail table with the trunk bus table (see
// snapshotFares).
func checkRail(ctx context.Context, trunk []fareRow) error {
	recs, err := dataGov(ctx, railFares)
	if err != nil {
		return err
	}
	type key struct{ fareType, band string }
	normal, early := map[key]string{}, map[key]string{}
	for _, r := range recs {
		ft := railFareType(r["fare_type"])
		upto, err := bandUpto(r["distance"])
		if ft == "" || err != nil {
			return fmt.Errorf("rail fares: unknown row %v", r)
		}
		if strings.HasPrefix(r["applicable_time"], "Before 7.45am") {
			early[key{ft, upto}] = r["fare_per_ride"]
		} else {
			normal[key{ft, upto}] = r["fare_per_ride"]
		}
	}
	for _, row := range trunk {
		for i, ft := range fareTypes {
			k := key{ft.name, row.uptoKm}
			if normal[k] != row.cents[i] {
				return fmt.Errorf("rail fare %s up to %q km is %s cents, trunk bus %s: rail fares now differ from bus fares, so internal/fares needs a rail table", ft.name, row.uptoKm, normal[k], row.cents[i])
			}
			n, _ := strconv.Atoi(normal[k])
			if want := strconv.Itoa(n - min(n, preDiscountCents)); early[k] != want {
				return fmt.Errorf("rail fare %s up to %q km before 7.45am is %s cents, expected %s: the pre-peak discount changed, update internal/fares", ft.name, row.uptoKm, early[k], want)
			}
		}
	}
	if len(normal) != len(trunk)*len(fareTypes) {
		return fmt.Errorf("rail fares: %d rows at all other timings, expected %d", len(normal), len(trunk)*len(fareTypes))
	}
	return nil
}

// railFareType maps the rail table's fare types ("Adult card fare",
// "Persons with diabilities card fare", sic) to ours.
func railFareType(s string) string {
	s = strings.ToLower(s)
	for _, ft := range fareTypes {
		if strings.HasPrefix(s, strings.SplitN(ft.column, "_", 2)[0]) {
			return ft.name
		}
	}
	return ""
}

type holiday struct{ date, name string }

// snapshotHolidays writes every public holiday in the data.gov.sg
// collection, one dataset per year plus a combined one.
func snapshotHolidays(ctx context.Context) error {
	ids, err := collectionDatasets(ctx, holidayColl)
	if err != nil {
		return err
	}
	byDate := map[string]string{}
	for _, id := range ids {
		recs, err := dataGov(ctx, id)
		if err != nil {
			return err
		}
		for _, r := range recs {
			if _, err := time.Parse(time.DateOnly, r["date"]); err != nil {
				return fmt.Errorf("holidays %s: bad date %q", id, r["date"])
			}
			byDate[r["date"]] = strings.ReplaceAll(r["holiday"], "’", "'")
		}
	}
	var all []holiday
	for d, n := range byDate {
		all = append(all, holiday{d, n})
	}
	slices.SortFunc(all, func(a, b holiday) int { return cmp.Compare(a.date, b.date) })
	if err := writeCSV(faresDir, "holidays.csv", []string{"date", "holiday"}, all, minHolidays, func(h holiday) []string {
		return []string{h.date, h.name}
	}); err != nil {
		return err
	}
	if last := all[len(all)-1].date[:4]; last <= strconv.Itoa(time.Now().Year()) {
		fmt.Printf("holidays.csv: only lists holidays up to %s; next year's are not out yet\n", last)
	}
	return nil
}

// record is a data.gov.sg row, every value as text.
type record map[string]string

// dataGov fetches every row of a data.gov.sg dataset. Unauthenticated
// clients are rate limited, so a 429 waits and tries again.
func dataGov(ctx context.Context, dataset string) ([]record, error) {
	u := dataGovURL + "?" + url.Values{"resource_id": {dataset}, "limit": {"10000"}}.Encode()
	var page struct {
		Success bool
		Result  struct {
			Total   int
			Records []map[string]any
		}
	}
	if err := getJSON(ctx, u, &page); err != nil {
		return nil, fmt.Errorf("%s: %w", dataset, err)
	}
	if !page.Success || len(page.Result.Records) != page.Result.Total {
		return nil, fmt.Errorf("%s: got %d of %d rows", dataset, len(page.Result.Records), page.Result.Total)
	}
	out := make([]record, len(page.Result.Records))
	for i, r := range page.Result.Records {
		out[i] = record{}
		for k, v := range r {
			out[i][k] = fmt.Sprint(v)
		}
	}
	return out, nil
}

func collectionDatasets(ctx context.Context, id string) ([]string, error) {
	var meta struct {
		Data struct {
			CollectionMetadata struct {
				ChildDatasets []string
			}
		}
	}
	if err := getJSON(ctx, collectionURL+id+"/metadata", &meta); err != nil {
		return nil, fmt.Errorf("collection %s: %w", id, err)
	}
	if ids := meta.Data.CollectionMetadata.ChildDatasets; len(ids) > 0 {
		return ids, nil
	}
	return nil, fmt.Errorf("collection %s: no datasets", id)
}

func getJSON(ctx context.Context, u string, v any) error {
	client := &http.Client{Timeout: 30 * time.Second}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, http.NoBody)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		if resp.StatusCode == http.StatusTooManyRequests && attempt < 5 {
			resp.Body.Close()
			time.Sleep(time.Duration(attempt+1) * 5 * time.Second)
			continue
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
			return errors.Join(errors.New("bad JSON"), err)
		}
		return nil
	}
}
