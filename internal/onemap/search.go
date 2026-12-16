package onemap

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/core"
)

const searchPath = "/api/common/elastic/search"

// Search looks up a place name, postal code or address (UC07).
//
// OneMap's search is fuzzy ("Bedpk" finds Bedok; "Bedok" finds 866 places), so
// this returns the first page of raw matches and the total found. Ranking and
// removing duplicates are core.NarrowPlaces' job.
func (c *Client) Search(ctx context.Context, query string) (places []core.Place, found int, err error) {
	q := url.Values{
		"searchVal":      {query},
		"returnGeom":     {"Y"}, // include coordinates
		"getAddrDetails": {"Y"}, // include address and postal code
		"pageNum":        {"1"},
	}
	body, err := c.get(ctx, "search", searchPath, q)
	if err != nil {
		return nil, 0, err
	}
	return ParseSearch(body)
}

type searchResponse struct {
	Found   int           `json:"found"`
	Results []searchMatch `json:"results"`
}

// searchMatch is one search result. OneMap sends every value as a string, and
// "NIL" for missing ones.
type searchMatch struct {
	SearchVal string `json:"SEARCHVAL"` // e.g. "PUNGGOL MRT STATION (NE17)"
	Address   string `json:"ADDRESS"`
	Postal    string `json:"POSTAL"`
	Latitude  string `json:"LATITUDE"`
	Longitude string `json:"LONGITUDE"`
}

// ParseSearch converts a OneMap search response. Matches without usable
// coordinates are skipped.
func ParseSearch(body []byte) ([]core.Place, int, error) {
	var r searchResponse
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, 0, fmt.Errorf("onemap: parse search: %w", err)
	}
	places := lo.FilterMap(r.Results, func(m searchMatch, _ int) (core.Place, bool) {
		ll, err := parseLatLng(m.Latitude, m.Longitude)
		return core.Place{Name: m.SearchVal, Address: m.Address, PostalCode: orEmpty(m.Postal), LatLng: ll}, err == nil
	})
	return places, r.Found, nil
}
