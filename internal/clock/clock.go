// Package clock provides the current time behind an interface, so everything
// that depends on "now" (the time picker, searches, recheck scheduling) can be
// tested with a fake clock that only moves when the test says so.
package clock

import (
	"sync"
	"time"
	_ "time/tzdata" // embed the zone database: the static binary's image may have none
)

// SGT is Asia/Singapore. LeaveBy handles every time in this zone: users,
// timetables and fares all run on Singapore time, and "today" and "tomorrow"
// in the time picker mean Singapore's days.
var SGT = mustLoadLocation("Asia/Singapore")

func mustLoadLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err) // cannot happen with the embedded database
	}
	return loc
}

// Clock reports the current time. It matches core.Clock.
type Clock interface {
	Now() time.Time
}

// Real is the system clock, in SGT.
type Real struct{}

func (Real) Now() time.Time { return time.Now().In(SGT) }

// Fake is a clock that moves only when Set or Advance is called. It is safe
// for concurrent use, since the code under test may read it from several
// goroutines.
type Fake struct {
	mu  sync.Mutex
	now time.Time
}

// NewFake returns a fake clock set to t, in SGT.
func NewFake(t time.Time) *Fake { return &Fake{now: t.In(SGT)} }

func (f *Fake) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// Set moves the clock to t, forwards or back.
func (f *Fake) Set(t time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = t.In(SGT)
}

// Advance moves the clock forward by d.
func (f *Fake) Advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
}
