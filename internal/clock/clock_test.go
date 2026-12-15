package clock

import (
	"testing"
	"time"
)

func TestFake(t *testing.T) {
	start := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	f := NewFake(start)
	if got := f.Now(); !got.Equal(start) || got.Location() != SGT {
		t.Fatalf("Now() = %v, want %v in SGT", got, start)
	}
	f.Advance(5 * time.Minute)
	if got := f.Now(); !got.Equal(start.Add(5 * time.Minute)) {
		t.Fatalf("after Advance, Now() = %v", got)
	}
	if Real.Now(Real{}).Location() != SGT {
		t.Fatal("Real clock is not in SGT")
	}
}
