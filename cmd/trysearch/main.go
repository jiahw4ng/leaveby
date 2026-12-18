// Command trysearch shows what OneMap returns for a place search and what the
// bot would do with it (UC07), for finding out why it offers the wrong
// places, or none.
//
//	go run ./cmd/trysearch "woodlands checkpoint" "punggol mrt"
//
// Credentials come from .env: ONEMAP_EMAIL and ONEMAP_PASSWORD.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/dotenv"
	"github.com/jiahw4ng/leaveby/internal/onemap"
	"github.com/jiahw4ng/leaveby/internal/transitdata"
)

// maxCandidates mirrors the bot's limit of the same name in
// internal/bot/place.go.
const maxCandidates = 5

// columnGap is the space between table columns.
const columnGap = 2

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	envFile := flag.String("env", ".env", "file with ONEMAP_EMAIL and ONEMAP_PASSWORD")
	flag.Parse()
	if flag.NArg() == 0 {
		return errors.New(`give at least one search, e.g. trysearch "woodlands checkpoint"`)
	}
	if err := dotenv.Load(*envFile); err != nil {
		return err
	}
	email, password := os.Getenv("ONEMAP_EMAIL"), os.Getenv("ONEMAP_PASSWORD")
	if email == "" || password == "" {
		return errors.New("ONEMAP_EMAIL and ONEMAP_PASSWORD must be set")
	}
	lta, err := transitdata.Load()
	if err != nil {
		return err
	}
	om := onemap.New(email, password, nil)
	for _, query := range flag.Args() {
		if err := show(context.Background(), om, lta.StationNamed, query); err != nil {
			return fmt.Errorf("%q: %w", query, err)
		}
	}
	return nil
}

// printingSearcher prints each search's raw matches as they come back.
type printingSearcher struct{ core.PlaceSearcher }

func (s printingSearcher) Search(ctx context.Context, query string) ([]core.Place, int, error) {
	matches, found, err := s.PlaceSearcher.Search(ctx, query)
	if err != nil {
		return nil, 0, err
	}
	fmt.Printf("\nOneMap for %q: %d found, %d returned\n", query, found, len(matches))
	return matches, found, printPlaces(matches)
}

// show prints one search's raw matches, the candidates left after narrowing,
// and the bot's reply.
func show(ctx context.Context, om *onemap.Client, stations core.StationLookup, query string) error {
	fmt.Printf("=== %q\n", query)
	m, err := core.FindPlaces(ctx, printingSearcher{om}, stations, query)
	if err != nil {
		return err
	}
	fmt.Printf("\nCandidates, best first: %d, exact match: %t\n", len(m.Candidates), m.Exact)
	if err := printPlaces(m.Candidates); err != nil {
		return err
	}
	fmt.Printf("\nBot: %s\n\n", verdict(m))
	return nil
}

// verdict follows the switch in the bot's placeInput.
func verdict(m core.PlaceMatches) string {
	n := len(m.Candidates)
	switch {
	case n == 0:
		return "no match"
	case m.Exact || n == 1 && !m.More:
		return "asks to confirm the first candidate"
	case n > maxCandidates || m.More:
		return fmt.Sprintf("offers the first %d as buttons, and says there are more", min(n, maxCandidates))
	default:
		return fmt.Sprintf("offers all %d as buttons", n)
	}
}

// printPlaces lists places with their distance from the first, which shows
// whether they are really one place.
func printPlaces(places []core.Place) error {
	w := tabwriter.NewWriter(os.Stdout, 0, 0, columnGap, ' ', 0)
	for i, p := range places {
		fmt.Fprintf(w, "%d\t%.6f,%.6f\t%.0f m\t%s\t%s\n",
			i+1, p.LatLng.Lat, p.LatLng.Lng, core.DistanceM(places[0].LatLng, p.LatLng), p.Name, p.Address)
	}
	return w.Flush()
}
