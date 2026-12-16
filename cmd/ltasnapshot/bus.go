package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"
)

const (
	dataMallURL     = "https://datamall2.mytransport.sg/ltaodataservice/"
	dataMallTimeout = 30 * time.Second
	pageLen         = 500 // DataMall returns 500 records per call
	// Fewer records than these means a broken answer, not a smaller network
	// (16 Dec 2026: 5,212 stops, 26,950 route rows, 604 services).
	minBusStops    = 4500
	minBusRoutes   = 20000
	minBusServices = 400
)

type busStop struct {
	Code        string  `json:"BusStopCode"`
	Road        string  `json:"RoadName"`
	Description string  `json:"Description"`
	Lat         float64 `json:"Latitude"`
	Lng         float64 `json:"Longitude"`
}

type busRoute struct {
	Service   string   `json:"ServiceNo"`
	Direction int      `json:"Direction"`
	Sequence  int      `json:"StopSequence"`
	StopCode  string   `json:"BusStopCode"`
	Distance  *float64 `json:"Distance"` // km from the first stop; null on a few rows
}

type busService struct {
	Service  string `json:"ServiceNo"`
	Category string `json:"Category"` // TRUNK, FEEDER, EXPRESS or CITY_LINK
}

// The bus snapshots are written sorted, so a refresh's diff shows only real
// changes.

func snapshotBusStops(ctx context.Context, key string) error {
	stops, err := fetchAll[busStop](ctx, key, "BusStops")
	if err != nil {
		return err
	}
	slices.SortFunc(stops, func(a, b busStop) int { return cmp.Compare(a.Code, b.Code) })
	return writeCSV(transitDir, "bus_stops.csv", []string{"code", "description", "road", "lat", "lng"}, stops, minBusStops, func(s busStop) []string {
		return []string{s.Code, s.Description, s.Road, ftoa(s.Lat), ftoa(s.Lng)}
	})
}

func snapshotBusRoutes(ctx context.Context, key string) error {
	routes, err := fetchAll[busRoute](ctx, key, "BusRoutes")
	if err != nil {
		return err
	}
	slices.SortFunc(routes, func(a, b busRoute) int {
		return cmp.Or(cmp.Compare(a.Service, b.Service), cmp.Compare(a.Direction, b.Direction), cmp.Compare(a.Sequence, b.Sequence))
	})
	return writeCSV(transitDir, "bus_routes.csv", []string{"service", "direction", "sequence", "stop_code", "distance_km"}, routes, minBusRoutes, func(r busRoute) []string {
		return []string{r.Service, strconv.Itoa(r.Direction), strconv.Itoa(r.Sequence), r.StopCode, distance(r.Distance)}
	})
}

// snapshotBusServices writes each service's category, for fares. Both
// directions of a service share it.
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

// fetchAll pages through a DataMall dataset with $skip until a page comes
// back empty.
func fetchAll[T any](ctx context.Context, key, dataset string) ([]T, error) {
	client := &http.Client{Timeout: dataMallTimeout}
	var all []T
	for skip := 0; ; skip += pageLen {
		page, err := fetchPage[T](ctx, client, key, dataset, skip)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", dataset, err)
		}
		if len(page) == 0 {
			return all, nil
		}
		all = append(all, page...)
	}
}

// fetchPage fetches the records of a dataset from index skip on.
func fetchPage[T any](ctx context.Context, client *http.Client, key, dataset string, skip int) ([]T, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s%s?$skip=%d", dataMallURL, dataset, skip), http.NoBody)
	if err != nil {
		return nil, err
	}
	req.Header.Set("AccountKey", key)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var page struct{ Value []T }
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
		return nil, err
	}
	return page.Value, nil
}

func ftoa(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func distance(d *float64) string {
	if d == nil {
		return ""
	}
	return ftoa(*d)
}
