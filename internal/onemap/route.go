package onemap

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
)

var _ core.Router = (*Client)(nil)

// Plan implements core.Router with OneMap's public transport routing. It
// always asks for 3 itineraries (the maximum) with intermediate stops.
// OneMap ignores arriveBy and maxWalkDistance, so neither is sent; core
// applies the filters.
func (c *Client) Plan(ctx context.Context, from, to core.LatLng, departAt time.Time, mode core.Mode) ([]core.Itinerary, error) {
	t := departAt.In(clock.SGT)
	q := url.Values{
		"start":                 {latLng(from)},
		"end":                   {latLng(to)},
		"routeType":             {"pt"},
		"date":                  {t.Format("01-02-2006")},
		"time":                  {t.Format("15:04:05")},
		"mode":                  {strings.ToUpper(string(mode))},
		"numItineraries":        {"3"},
		"showIntermediateStops": {"true"},
	}
	body, err := c.get(ctx, "route", "/api/public/routingsvc/route", q)
	if err != nil {
		return nil, err
	}
	return ParseRoute(body)
}

func latLng(p core.LatLng) string {
	return strconv.FormatFloat(p.Lat, 'f', 6, 64) + "," + strconv.FormatFloat(p.Lng, 'f', 6, 64)
}

type routeResponse struct {
	Error string `json:"error"`
	Plan  *struct {
		Itineraries []struct {
			Duration     int64   `json:"duration"` // seconds
			StartTime    int64   `json:"startTime"`
			EndTime      int64   `json:"endTime"`
			WalkDistance float64 `json:"walkDistance"`
			Transfers    int     `json:"transfers"`
			Fare         string  `json:"fare"`
			Legs         []struct {
				Mode              string     `json:"mode"`
				TransitLeg        bool       `json:"transitLeg"`
				RouteShortName    string     `json:"routeShortName"`
				StartTime         int64      `json:"startTime"`
				EndTime           int64      `json:"endTime"`
				Distance          float64    `json:"distance"`
				From              stopJSON   `json:"from"`
				To                stopJSON   `json:"to"`
				IntermediateStops []stopJSON `json:"intermediateStops"`
			} `json:"legs"`
		} `json:"itineraries"`
	} `json:"plan"`
}

type stopJSON struct {
	Name     string `json:"name"`
	StopCode string `json:"stopCode"`
}

func (s stopJSON) stop() core.Stop { return core.Stop{Code: s.StopCode, Name: s.Name} }

// ParseRoute converts a OneMap routing response into core itineraries.
// Paging fields (metadata, page cursors) are ignored.
func ParseRoute(body []byte) ([]core.Itinerary, error) {
	var r routeResponse
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("onemap: parse route: %w", err)
	}
	if r.Error != "" {
		return nil, fmt.Errorf("onemap: route: %s", r.Error)
	}
	if r.Plan == nil {
		return nil, fmt.Errorf("onemap: route: response has no plan")
	}
	out := make([]core.Itinerary, 0, len(r.Plan.Itineraries))
	for _, ri := range r.Plan.Itineraries {
		it := core.Itinerary{
			Start:        ms(ri.StartTime),
			End:          ms(ri.EndTime),
			Duration:     time.Duration(ri.Duration) * time.Second,
			WalkDistance: ri.WalkDistance,
			Transfers:    ri.Transfers,
			OneMapFare:   ri.Fare,
		}
		for _, rl := range ri.Legs {
			l := core.Leg{
				Mode:     rl.Mode,
				Transit:  rl.TransitLeg,
				From:     rl.From.stop(),
				To:       rl.To.stop(),
				Start:    ms(rl.StartTime),
				End:      ms(rl.EndTime),
				Distance: rl.Distance,
			}
			if rl.TransitLeg {
				l.RouteShortName = rl.RouteShortName
				for _, s := range rl.IntermediateStops {
					l.Intermediate = append(l.Intermediate, s.stop())
				}
			}
			it.Legs = append(it.Legs, l)
		}
		out = append(out, it)
	}
	return out, nil
}

func ms(v int64) time.Time { return time.UnixMilli(v).In(clock.SGT) }
