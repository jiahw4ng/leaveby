package core

// modePlan is the OneMap mode to request for a user's mode filters, and an
// optional second mode to request when the first leaves nothing after mode
// filtering.
type modePlan struct {
	Primary     Mode
	Fallback    Mode
	HasFallback bool
}

// chooseMode picks OneMap's mode from the user's filters. A transit request
// returns only the routes OneMap considers best, so filtering its result can
// leave nothing; the table in the design avoids that:
//
//	Bus, MRT and LRT      transit
//	Bus only              bus
//	MRT and/or LRT        rail (drop TRAM or SUBWAY legs as needed)
//	Bus and MRT, no LRT   transit, then bus if no itinerary survives
//	Bus and LRT, no MRT   transit, then bus if no itinerary survives
func chooseMode(p Prefs) modePlan {
	switch {
	case p.AllModesOn():
		return modePlan{Primary: ModeTransit}
	case p.BusOn && !p.MRTOn && !p.LRTOn:
		return modePlan{Primary: ModeBus}
	case !p.BusOn:
		return modePlan{Primary: ModeRail}
	default: // bus plus exactly one of MRT and LRT
		return modePlan{Primary: ModeTransit, Fallback: ModeBus, HasFallback: true}
	}
}
