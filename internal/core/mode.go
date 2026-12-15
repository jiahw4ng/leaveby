package core

// modePlan is which OneMap mode to request for a user's mode filters, and an
// optional second mode to request when the first leaves nothing usable.
type modePlan struct {
	primary     Mode
	fallback    Mode
	hasFallback bool
}

// chooseMode picks OneMap's mode from the user's filters.
//
// A transit request returns only the routes OneMap considers best, so
// filtering its result can leave nothing even though other routes exist: for
// Keat Hong to Bukit Panjang it returns the LRT alone, though buses work too.
// Hence the design's table:
//
//	Bus, MRT and LRT      transit
//	Bus only              bus
//	MRT and/or LRT        rail (filter 4 then drops TRAM or SUBWAY as needed)
//	Bus and MRT, no LRT   transit, then bus if no itinerary survives
//	Bus and LRT, no MRT   transit, then bus if no itinerary survives
func chooseMode(p Prefs) modePlan {
	switch {
	case p.AllModesOn():
		return modePlan{primary: ModeTransit}
	case p.BusOn && !p.MRTOn && !p.LRTOn:
		return modePlan{primary: ModeBus}
	case !p.BusOn:
		return modePlan{primary: ModeRail}
	default: // bus plus exactly one of MRT and LRT
		return modePlan{primary: ModeTransit, fallback: ModeBus, hasFallback: true}
	}
}
