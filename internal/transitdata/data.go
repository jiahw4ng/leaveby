// Package transitdata matches the stops in a router's itineraries to LTA's
// codes: 5-digit bus stop codes and station codes such as NE12. Google
// returns only a stop's name and location, while LTA Bus Arrival and the
// train disruption check work on codes.
//
// It holds LTA DataMall snapshots, embedded in the binary and refreshed by
// cmd/ltasnapshot (bus_stops.csv, bus_routes.csv), plus a station table kept
// by hand (stations.csv). No I/O at runtime.
//
// stations.csv is LTA's "Train Station Codes and Chinese Names" (DataMall
// static data, Geospatial; the copy dated 27 Jan 2025), plus the open
// stations it lacks (Circle Line stage 6, CC30-CC34), both written by
// cmd/ltasnapshot. A station missing from the table shows up as a train leg
// whose stations passed disagree with Google's stop count; the tests check
// this on real legs. Repeated codes are ignored.
package transitdata

import (
	"bytes"
	"embed"
	"encoding/csv"
	"fmt"
	"math"
	"strconv"

	"github.com/jiahw4ng/leaveby/internal/core"
)

//go:embed data/bus_stops.csv data/bus_routes.csv data/stations.csv
var files embed.FS

// Data is the loaded snapshot. It is read-only, so one Data can serve every
// request concurrently.
type Data struct {
	stops    map[string]busStop     // by code
	services map[string][]direction // by service number
	stations map[string][]station   // by normalised name
	byPrefix map[string][]station   // by line prefix, in code order
	// malaysian holds LTA's bus stops in Malaysia, and crossBorder the
	// services that call at them (see markMalaysia).
	malaysian   map[string]bool
	crossBorder map[string]bool
}

type busStop struct {
	code, description string
	latLng            core.LatLng
}

// direction is one direction of a bus service: its stops in order. Loop
// services have one direction, which starts and ends at the interchange.
type direction []routeStop

// routeStop is a stop on a direction, with BusRoutes' distance from the
// direction's first stop: the distance fares are charged on. km is NaN on
// the few rows without one.
type routeStop struct {
	busStop
	km float64
}

// station is one line's station: Paya Lebar is two stations, CC9 and EW8.
type station struct {
	code, name string
	prefix     string // letters of the code: NE, CC, PTC
	number     int    // digits of the code; 0 for PTC and STC
}

// Load parses the embedded snapshot.
func Load() (*Data, error) {
	d := &Data{
		stops:       map[string]busStop{},
		services:    map[string][]direction{},
		stations:    map[string][]station{},
		byPrefix:    map[string][]station{},
		malaysian:   map[string]bool{},
		crossBorder: map[string]bool{},
	}
	if err := d.loadStops(); err != nil {
		return nil, err
	}
	if err := d.loadRoutes(); err != nil {
		return nil, err
	}
	d.markMalaysia()
	if err := d.loadStations(); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *Data) loadStops() error {
	return eachRecord("bus_stops.csv", func(r []string) error {
		lat, err1 := strconv.ParseFloat(r[3], 64)
		lng, err2 := strconv.ParseFloat(r[4], 64)
		if err1 != nil || err2 != nil {
			return fmt.Errorf("bus stop %s: bad location", r[0])
		}
		d.stops[r[0]] = busStop{code: r[0], description: r[1], latLng: core.LatLng{Lat: lat, Lng: lng}}
		return nil
	})
}

// loadRoutes reads bus_routes.csv, which is sorted by service, direction
// and sequence. Stops missing from bus_stops.csv are skipped.
func (d *Data) loadRoutes() error {
	var service, dir string
	return eachRecord("bus_routes.csv", func(r []string) error {
		s, ok := d.stops[r[3]]
		if !ok {
			return nil
		}
		stop := routeStop{busStop: s, km: math.NaN()}
		if r[4] != "" {
			km, err := strconv.ParseFloat(r[4], 64)
			if err != nil {
				return fmt.Errorf("bus route %s: bad distance %q", r[0], r[4])
			}
			stop.km = km
		}
		dirs := d.services[r[0]]
		if r[0] != service || r[1] != dir {
			service, dir = r[0], r[1]
			dirs = append(dirs, nil)
		}
		dirs[len(dirs)-1] = append(dirs[len(dirs)-1], stop)
		d.services[r[0]] = dirs
		return nil
	})
}

func (d *Data) loadStations() error {
	seen := map[string]bool{}
	return eachRecord("stations.csv", func(r []string) error {
		if seen[r[0]] {
			return nil // a hand-added row LTA's file now has too
		}
		seen[r[0]] = true
		s := newStation(r[0], r[1])
		d.stations[normaliseStation(s.name)] = append(d.stations[normaliseStation(s.name)], s)
		d.byPrefix[s.prefix] = append(d.byPrefix[s.prefix], s)
		return nil
	})
}

func newStation(code, name string) station {
	i := len(code)
	for i > 0 && code[i-1] >= '0' && code[i-1] <= '9' {
		i--
	}
	n, _ := strconv.Atoi(code[i:])
	return station{code: code, name: name, prefix: code[:i], number: n}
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
