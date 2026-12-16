// Package core holds LeaveBy's planning logic: everything that decides when a
// user must leave, with no I/O of its own.
//
// Routing, live transport data and the clock all come in through the
// interfaces in ports.go, so every algorithm runs unchanged against Google Routes
// in production and against coretest's fake timetables in tests.
//
// The main entry points, by use case:
//
//	UC01 Find latest departure   Planner.Plan, RouteOptions, Planner.SafeDeparture
//	UC04 Missed-departure        Planner.Fallback
//	UC07 Resolve place           NarrowPlaces
//
// See "LeaveBy design.md", sections Core algorithms and Itinerary filters, for
// why the search works the way it does.
package core
