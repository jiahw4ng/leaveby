package onemap

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// Search looks up a place name, postal code or address. It returns the first
// page of raw matches (OneMap search is fuzzy) and the total found; removing
// near-duplicates and ranking is left to core.NarrowPlaces (UC07).
func (c *Client) Search(ctx context.Context, query string) (places []core.Place, found int, err error) {
	q := url.Values{
		"searchVal":      {query},
		"returnGeom":     {"Y"},
		"getAddrDetails": {"Y"},
		"pageNum":        {"1"},
	}
	body, err := c.get(ctx, "search", "/api/common/elastic/search", q)
	if err != nil {
		return nil, 0, err
	}
	return ParseSearch(body)
}

// ParseSearch converts a OneMap search response.
func ParseSearch(body []byte) ([]core.Place, int, error) {
	var r struct {
		Found   int `json:"found"`
		Results []struct {
			SearchVal string `json:"SEARCHVAL"`
			Address   string `json:"ADDRESS"`
			Postal    string `json:"POSTAL"`
			Latitude  string `json:"LATITUDE"`
			Longitude string `json:"LONGITUDE"`
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, 0, fmt.Errorf("onemap: parse search: %w", err)
	}
	out := make([]core.Place, 0, len(r.Results))
	for _, m := range r.Results {
		ll, err := parseLatLng(m.Latitude, m.Longitude)
		if err != nil {
			continue
		}
		out = append(out, core.Place{Name: m.SearchVal, Address: m.Address, PostalCode: postal(m.Postal), LatLng: ll})
	}
	return out, r.Found, nil
}

// Reverse finds the nearest address to a point, within 40 m. ok is false when
// OneMap finds nothing, as along Lim Chu Kang Road.
func (c *Client) Reverse(ctx context.Context, p core.LatLng) (place core.Place, ok bool, err error) {
	q := url.Values{
		"location":      {latLng(p)},
		"buffer":        {"40"},
		"addressType":   {"All"},
		"otherFeatures": {"N"},
	}
	body, err := c.get(ctx, "revgeocode", "/api/public/revgeocode", q)
	if err != nil {
		return core.Place{}, false, err
	}
	return ParseReverse(body)
}

// ParseReverse converts a OneMap reverse geocode response, taking the first
// (nearest) match.
func ParseReverse(body []byte) (core.Place, bool, error) {
	var r struct {
		GeocodeInfo []struct {
			BuildingName string `json:"BUILDINGNAME"`
			Block        string `json:"BLOCK"`
			Road         string `json:"ROAD"`
			PostalCode   string `json:"POSTALCODE"`
			Latitude     string `json:"LATITUDE"`
			Longitude    string `json:"LONGITUDE"`
		} `json:"GeocodeInfo"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return core.Place{}, false, fmt.Errorf("onemap: parse revgeocode: %w", err)
	}
	if len(r.GeocodeInfo) == 0 {
		return core.Place{}, false, nil
	}
	g := r.GeocodeInfo[0]
	ll, err := parseLatLng(g.Latitude, g.Longitude)
	if err != nil {
		return core.Place{}, false, fmt.Errorf("onemap: parse revgeocode: %w", err)
	}
	var addr []string
	for _, s := range []string{g.Block, g.Road, g.BuildingName} {
		if s != "" && s != "NIL" {
			addr = append(addr, s)
		}
	}
	name := g.BuildingName
	if name == "" || name == "NIL" {
		name = strings.Join(addr, " ")
	}
	return core.Place{Name: name, Address: strings.Join(addr, " "), PostalCode: postal(g.PostalCode), LatLng: ll}, true, nil
}

func parseLatLng(lat, lng string) (core.LatLng, error) {
	la, err := strconv.ParseFloat(lat, 64)
	if err != nil {
		return core.LatLng{}, err
	}
	lo, err := strconv.ParseFloat(lng, 64)
	if err != nil {
		return core.LatLng{}, err
	}
	return core.LatLng{Lat: la, Lng: lo}, nil
}

func postal(s string) string {
	if s == "NIL" {
		return ""
	}
	return s
}
