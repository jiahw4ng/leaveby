// Command try runs the core planner against real data, for checking latest
// departures by hand before the bot exists: OneMap finds the places, Google
// Routes plans the routes.
//
//	go run ./cmd/try -from "Bartley MRT" -to "Oasis LRT" -arrive 13:00 -tomorrow
//
// Places can be search text or "lat,lng". Credentials come from .env:
// ONEMAP_EMAIL, ONEMAP_PASSWORD and GOOGLE_MAPS_API_KEY.
//
// The files: config.go reads flags and credentials, services.go builds the
// clients, places.go resolves places, and report.go prints the results.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := parseConfig()
	if err != nil {
		return err
	}
	ctx := context.Background()
	svc, err := connect(ctx, cfg)
	if err != nil {
		return err
	}
	defer svc.close()

	from, err := resolve(ctx, svc.oneMap, svc.stations, cfg.from)
	if err != nil {
		return fmt.Errorf("-from: %w", err)
	}
	to, err := resolve(ctx, svc.oneMap, svc.stations, cfg.to)
	if err != nil {
		return fmt.Errorf("-to: %w", err)
	}
	printTrip(from, to, cfg)

	planner := core.Planner{Router: svc.router, Clock: clock.Real{}}
	started := time.Now()
	res, err := planner.Plan(ctx, from.LatLng, to.LatLng, cfg.arriveBy, cfg.prefs)
	if err != nil {
		return err
	}
	printSearchStats(time.Since(started), svc.google.Calls(), res)

	if res.Kind == core.PlanNoRoute {
		printNoRoute(res, cfg.arriveBy)
		return nil
	}
	printRelaxed(res, cfg.prefs)
	fareOf := svc.fares.For(res.Prefs.FareType)
	opts := core.RouteOptions(res.Search.Routes, fareOf)
	printOptions(opts)
	printRoutes(res.Search.Routes, fareOf)

	// Safe departure and fallback search under the same rules as the routes
	// offered, which may be relaxed.
	leaveLatest := opts[0].Itinerary
	trip := tripQuery{from: from.LatLng, to: to.LatLng, arriveBy: cfg.arriveBy, prefs: res.Prefs}
	printChosen(ctx, planner, res.Search, leaveLatest, trip)

	fmt.Printf("\nTotal Google routing requests: %d\nRoutes: Google Maps\n", svc.google.Calls())
	return nil
}

// tripQuery is what the per-route searches for a chosen route need.
type tripQuery struct {
	from, to core.LatLng
	arriveBy time.Time
	prefs    core.Prefs
}
