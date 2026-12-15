// Package coretest provides fakes for testing core without the network.
//
// Its Router answers from small hand-made timetables and behaves the way the
// design's API tests found OneMap to behave: it searches forwards only,
// returns one run per route departing after the requested time, at most 3 per
// call, ordered by arrival, and can be told to leave routes out of some calls
// or to fail, as OneMap sometimes does.
package coretest
