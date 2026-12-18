package transitdata_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/transitdata"
)

func TestStationNamed(t *testing.T) {
	d, err := transitdata.Load()
	require.NoError(t, err)
	for query, want := range map[string]string{
		"jurong east":      "Jurong East MRT",
		"Jurong East MRT":  "Jurong East MRT",
		"King Albert Park": "King Albert Park MRT",
		"siglap":           "Siglap MRT",
		"one-north":        "one-north MRT",
		"punggol":          "Punggol MRT", // also an LRT station
		"fajar":            "Fajar LRT",
		"jurong":           "",
		"tampines mall":    "",
		"":                 "",
	} {
		got, ok := d.StationNamed(query)
		require.Equal(t, want, got, query)
		require.Equal(t, want != "", ok, query)
	}
}
