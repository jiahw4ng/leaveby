package onemap

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/core"
)

const (
	reversePath = "/api/public/revgeocode"
	// reverseBufferM is how far from the point reverse geocoding looks.
	reverseBufferM = "40"
)

// Reverse finds the nearest address to a shared Telegram location, to label
// it (UC07 2d). The caller keeps routing from the user's own pin: the address
// is for display only. ok is false when OneMap finds nothing nearby, as
// along Lim Chu Kang Road.
func (c *Client) Reverse(ctx context.Context, p core.LatLng) (place core.Place, ok bool, err error) {
	q := url.Values{
		"location":      {formatLatLng(p)},
		"buffer":        {reverseBufferM},
		"addressType":   {"All"},
		"otherFeatures": {"N"},
	}
	body, err := c.get(ctx, "revgeocode", reversePath, q)
	if err != nil {
		return core.Place{}, false, err
	}
	return ParseReverse(body)
}

type reverseResponse struct {
	GeocodeInfo []reverseMatch `json:"GeocodeInfo"`
}

// reverseMatch is one nearby address. Missing values are "NIL".
type reverseMatch struct {
	BuildingName string `json:"BUILDINGNAME"`
	Block        string `json:"BLOCK"`
	Road         string `json:"ROAD"`
	PostalCode   string `json:"POSTALCODE"`
	Latitude     string `json:"LATITUDE"`
	Longitude    string `json:"LONGITUDE"`
}

// ParseReverse converts a OneMap reverse geocode response, taking the first,
// nearest match.
func ParseReverse(body []byte) (core.Place, bool, error) {
	var r reverseResponse
	if err := json.Unmarshal(body, &r); err != nil {
		return core.Place{}, false, fmt.Errorf("onemap: parse revgeocode: %w", err)
	}
	if len(r.GeocodeInfo) == 0 {
		return core.Place{}, false, nil
	}
	return r.GeocodeInfo[0].toPlace()
}

// toPlace names the place after its building, or its block and road when it
// has none ("90 BARTLEY ROAD BARTLEY MRT STATION" has both).
func (m reverseMatch) toPlace() (core.Place, bool, error) {
	ll, err := parseLatLng(m.Latitude, m.Longitude)
	if err != nil {
		return core.Place{}, false, fmt.Errorf("onemap: parse revgeocode: %w", err)
	}
	parts := lo.Compact(lo.Map([]string{m.Block, m.Road, m.BuildingName}, func(s string, _ int) string { return orEmpty(s) }))
	address := strings.Join(parts, " ")
	return core.Place{
		Name:       lo.CoalesceOrEmpty(orEmpty(m.BuildingName), address),
		Address:    address,
		PostalCode: orEmpty(m.PostalCode),
		LatLng:     ll,
	}, true, nil
}
