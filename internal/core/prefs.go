package core

import "time"

// Prefs are the user's routing preferences (UC05), as stored on the users
// table. At least one of BusOn, MRTOn and LRTOn is always true.
type Prefs struct {
	BusOn    bool `json:"bus_on"`
	MRTOn    bool `json:"mrt_on"`
	LRTOn    bool `json:"lrt_on"`
	MaxWalkM int  `json:"max_walk_m"` // itineraries walking further are dropped
	// BufferMin sets the safe departure: the latest run arriving this many
	// minutes before the arrival time.
	BufferMin int    `json:"buffer_min"`
	FareType  string `json:"fare_type"` // adult, student, senior, workfare or disability
}

// A new user's preferences, as UC05 specifies, and the users table's
// column defaults.
const (
	defaultMaxWalkM  = 1000
	defaultBufferMin = 10
	defaultFareType  = "adult"
)

// DefaultPrefs are a new user's preferences: every mode on.
func DefaultPrefs() Prefs {
	return Prefs{BusOn: true, MRTOn: true, LRTOn: true, MaxWalkM: defaultMaxWalkM, BufferMin: defaultBufferMin, FareType: defaultFareType}
}

// AllModesOn reports whether bus, MRT and LRT are all on.
func (p Prefs) AllModesOn() bool { return p.BusOn && p.MRTOn && p.LRTOn }

// WithAllModes returns a copy of p with every mode on, for the UC01 7b
// retry.
func (p Prefs) WithAllModes() Prefs {
	p.BusOn, p.MRTOn, p.LRTOn = true, true, true
	return p
}

// Buffer returns BufferMin as a duration.
func (p Prefs) Buffer() time.Duration { return time.Duration(p.BufferMin) * time.Minute }

// Modes returns the modes a routing request for p allows.
func (p Prefs) Modes() Modes { return Modes{Bus: p.BusOn, MRT: p.MRTOn, LRT: p.LRTOn} }

// allowsLegMode reports whether a transit leg of this mode is allowed.
// Unknown transit modes (ferries, cable cars) are never allowed: LeaveBy
// plans bus, MRT and LRT only.
func (p Prefs) allowsLegMode(legMode string) bool {
	switch legMode {
	case LegBus:
		return p.BusOn
	case LegMRT:
		return p.MRTOn
	case LegLRT:
		return p.LRTOn
	default:
		return false
	}
}
