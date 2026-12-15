// Package clock provides the current time behind an interface, so code that
// depends on "now" can be tested with a fake clock.
package clock

import (
	"sync"
	"time"
	_ "time/tzdata" // embed the zone database so the static binary can load Asia/Singapore
)

// SGT is Asia/Singapore. LeaveBy handles every time in this zone.
var SGT = mustLoad("Asia/Singapore")

func mustLoad(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// Clock reports the current time.
type Clock interface {
	Now() time.Time
}

// Real is the system clock, in SGT.
type Real struct{}

func (Real) Now() time.Time { return time.Now().In(SGT) }

// Fake is a clock that only moves when told to. It is safe for concurrent use.
type Fake struct {
	mu  sync.Mutex
	now time.Time
}

// NewFake returns a fake clock set to t.
func NewFake(t time.Time) *Fake { return &Fake{now: t.In(SGT)} }

func (f *Fake) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// Set moves the clock to t.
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
