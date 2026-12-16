package core

// Fare is a computed journey fare.
type Fare struct {
	Cents  int  `json:"cents"`
	Approx bool `json:"approx"` // e.g. journeys that include an express bus
}

// FareFunc computes an itinerary's fare for the user's fare type at its
// departure time. ok is false when no fare can be computed. The fares
// package provides the real one; tests pass small lookup tables.
type FareFunc func(it Itinerary) (f Fare, ok bool)
