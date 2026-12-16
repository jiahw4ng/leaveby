package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/onemap"
)

// maxCandidatesShown is how many other candidates an ambiguous place lists.
const maxCandidatesShown = 5

// resolve turns "lat,lng" or search text into a place.
func resolve(ctx context.Context, om *onemap.Client, s string) (core.Place, error) {
	if ll, ok := parseLatLng(s); ok {
		return labelPin(ctx, om, ll), nil
	}
	return searchPlace(ctx, om, s)
}

// parseLatLng reads "lat,lng"; ok is false for anything else.
func parseLatLng(s string) (core.LatLng, bool) {
	latText, lngText, ok := strings.Cut(s, ",")
	if !ok {
		return core.LatLng{}, false
	}
	lat, errLat := strconv.ParseFloat(strings.TrimSpace(latText), 64)
	lng, errLng := strconv.ParseFloat(strings.TrimSpace(lngText), 64)
	return core.LatLng{Lat: lat, Lng: lng}, errLat == nil && errLng == nil
}

// labelPin names a pin by reverse geocoding it, as the bot does for a shared
// location. Routing always starts from the pin itself, not the address.
func labelPin(ctx context.Context, om *onemap.Client, ll core.LatLng) core.Place {
	p, found, err := om.Reverse(ctx, ll)
	if err != nil || !found {
		return core.Place{Name: "Shared location", LatLng: ll}
	}
	p.LatLng = ll
	return p
}

// searchPlace takes the top candidate for search text, listing the others
// when the match is ambiguous.
func searchPlace(ctx context.Context, om *onemap.Client, text string) (core.Place, error) {
	matches, found, err := om.Search(ctx, text)
	if err != nil {
		return core.Place{}, err
	}
	cands, exact := core.NarrowPlaces(text, matches)
	if len(cands) == 0 {
		return core.Place{}, fmt.Errorf("no match for %q", text)
	}
	if !exact && len(cands) > 1 {
		warnAmbiguous(text, cands, found)
	}
	return cands[0], nil
}

func warnAmbiguous(text string, cands []core.Place, found int) {
	fmt.Fprintf(os.Stderr, "note: %q has %d candidates (from %d OneMap matches), using the first; be more specific to pick another:\n", text, len(cands), found)
	for _, c := range cands[:min(len(cands), maxCandidatesShown)] {
		fmt.Fprintf(os.Stderr, "      %s\n", c.Name)
	}
	if more := len(cands) - maxCandidatesShown; more > 0 {
		fmt.Fprintf(os.Stderr, "      ... and %d more\n", more)
	}
}
