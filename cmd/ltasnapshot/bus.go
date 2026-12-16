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
	dataMallURL = "https://datamall2.mytransport.sg/ltaodataservice/"
	pageLen     = 500 // DataMall returns 500 records per call
	// Fewer records than these means a broken answer, not a smaller network
	// (16 Dec 2026: 5,212 stops, 26,950 route rows).
	minBusStops  = 4500
	minBusRoutes = 20000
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

// snapshotBus fetches every bus stop and route row from the DataMall API and
// writes them sorted, so a refresh's diff shows only real changes.
func snapshotBus(ctx context.Context, key string) error {
	stops, err := fetchAll[busStop](ctx, key, "BusStops")
	if err != nil {
		return err
	}
	slices.SortFunc(stops, func(a, b busStop) int { return cmp.Compare(a.Code, b.Code) })
	err = writeCSV(transitDir, "bus_stops.csv", []string{"code", "description", "road", "lat", "lng"}, stops, minBusStops, func(s busStop) []string {
		return []string{s.Code, s.Description, s.Road, ftoa(s.Lat), ftoa(s.Lng)}
	})
	if err != nil {
		return err
	}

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

// fetchAll pages through a DataMall dataset with $skip until a page comes
// back empty.
func fetchAll[T any](ctx context.Context, key, dataset string) ([]T, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	var all []T
	for skip := 0; ; skip += pageLen {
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
		var page struct{ Value []T }
		err = json.NewDecoder(resp.Body).Decode(&page)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("%s: HTTP %d", dataset, resp.StatusCode)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", dataset, err)
		}
		if len(page.Value) == 0 {
			return all, nil
		}
		all = append(all, page.Value...)
	}
}

func ftoa(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func distance(d *float64) string {
	if d == nil {
		return ""
	}
	return ftoa(*d)
}
