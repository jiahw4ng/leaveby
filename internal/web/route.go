package web

import (
	"encoding/json"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
)

// routeJSON is the route as the page reads it. Times are SGT clock times,
// "15:04", so the page needs no time zone.
type routeJSON struct {
	From     pointJSON `json:"from"`
	To       pointJSON `json:"to"`
	Leave    string    `json:"leave"`
	Arrive   string    `json:"arrive"`
	ArriveBy string    `json:"arrive_by"`
	Legs     []legJSON `json:"legs"`
	// WalkM is the walking of all the walk legs, in metres.
	WalkM     int       `json:"walk_m"`
	Transfers int       `json:"transfers"`
	Fare      *fareJSON `json:"fare,omitempty"` // absent when unknown
}

type fareJSON struct {
	Cents  int  `json:"cents"`
	Approx bool `json:"approx"` // e.g. with an express bus
}

type pointJSON struct {
	Name string  `json:"name,omitempty"`
	Lat  float64 `json:"lat"`
	Lng  float64 `json:"lng"`
}

type legJSON struct {
	Mode      string      `json:"mode"`           // walk, bus, mrt or lrt
	Line      string      `json:"line,omitempty"` // "158", "NE"
	From      pointJSON   `json:"from"`
	To        pointJSON   `json:"to"`
	Stops     []pointJSON `json:"stops,omitempty"` // passed without alighting
	Start     string      `json:"start"`
	End       string      `json:"end"`
	DistanceM int         `json:"distance_m"`
	// Path is Google encoded polylines, in order. Without it the page
	// draws straight lines through the stops.
	Path []string `json:"path,omitempty"`
}

func toRouteJSON(r bot.MapRoute) routeJSON {
	it := r.Itinerary
	return routeJSON{
		From:      place(r.From),
		To:        place(r.To),
		Leave:     hhmm(it.Start),
		Arrive:    hhmm(it.End),
		ArriveBy:  hhmm(r.ArriveBy),
		WalkM:     int(math.Round(it.WalkDistance)),
		Transfers: it.Transfers,
		Fare:      fare(r),
		Legs: lo.Map(it.Legs, func(l core.Leg, _ int) legJSON {
			return legJSON{
				Mode:      strings.ToLower(l.Mode),
				Line:      l.RouteShortName,
				From:      stop(l.From),
				To:        stop(l.To),
				Stops:     lo.Map(l.Intermediate, func(s core.Stop, _ int) pointJSON { return stop(s) }),
				Start:     hhmm(l.Start),
				End:       hhmm(l.End),
				DistanceM: int(math.Round(l.Distance)),
				Path:      l.Path,
			}
		}),
	}
}

func fare(r bot.MapRoute) *fareJSON {
	if !r.HasFare {
		return nil
	}
	return &fareJSON{Cents: r.Fare.Cents, Approx: r.Fare.Approx}
}

func place(p core.Place) pointJSON {
	return pointJSON{Name: p.Name, Lat: p.LatLng.Lat, Lng: p.LatLng.Lng}
}

func stop(s core.Stop) pointJSON {
	return pointJSON{Name: s.Name, Lat: s.LatLng.Lat, Lng: s.LatLng.Lng}
}

func hhmm(t time.Time) string { return t.In(clock.SGT).Format("15:04") }

func writeJSON(w http.ResponseWriter, log *slog.Logger, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Warn("write json", "err", err)
	}
}
