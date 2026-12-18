package onemap

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/core"
)

const (
	searchPath = "/api/common/elastic/search"
	// maxSearchPages is how many pages of 10 matches Search reads. A page is
	// sorted by name and the place meant can be on a later one: for "jalan
	// besar", the road itself is on page 2.
	maxSearchPages = 3
)

// Search looks up a place name, postal code or address (UC07).
//
// OneMap's search is fuzzy ("Bedpk" finds Bedok; "Bedok" finds 866 places), so
// this returns the raw matches of the first few pages and the total found.
// Ranking and removing duplicates are core.NarrowPlaces' job.
//
// If a later page fails, the pages before it are returned: found then shows
// that some are missing.
func (c *Client) Search(ctx context.Context, query string) (places []core.Place, found int, err error) {
	for page := 1; page <= maxSearchPages; page++ {
		r, err := c.searchPage(ctx, query, page)
		if err != nil {
			if page > 1 {
				break
			}
			return nil, 0, err
		}
		places, found = append(places, r.Places...), r.Found
		if page >= r.Pages {
			break
		}
	}
	return places, found, nil
}

func (c *Client) searchPage(ctx context.Context, query string, page int) (SearchPage, error) {
	q := url.Values{
		"searchVal":      {query},
		"returnGeom":     {"Y"}, // include coordinates
		"getAddrDetails": {"Y"}, // include address and postal code
		"pageNum":        {strconv.Itoa(page)},
	}
	body, err := c.get(ctx, "search", searchPath, q)
	if err != nil {
		return SearchPage{}, err
	}
	return ParseSearch(body)
}

// SearchPage is one page of search results.
type SearchPage struct {
	Places []core.Place
	Found  int // matches on all pages
	Pages  int
}

type searchResponse struct {
	Found   int           `json:"found"`
	Pages   int           `json:"totalNumPages"`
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
func ParseSearch(body []byte) (SearchPage, error) {
	var r searchResponse
	if err := json.Unmarshal(body, &r); err != nil {
		return SearchPage{}, fmt.Errorf("onemap: parse search: %w", err)
	}
	places := lo.FilterMap(r.Results, func(m searchMatch, _ int) (core.Place, bool) {
		ll, err := parseLatLng(m.Latitude, m.Longitude)
		return core.Place{Name: m.SearchVal, Address: m.Address, PostalCode: orEmpty(m.Postal), LatLng: ll}, err == nil
	})
	return SearchPage{Places: places, Found: r.Found, Pages: r.Pages}, nil
}
