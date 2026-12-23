package core_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
)

func TestDays(t *testing.T) {
	d := core.Days(0).Toggle(0).Toggle(3)
	assert.Equal(t, core.Days(0b1001000), d, "Monday and Thursday")
	assert.True(t, d.Has(0))
	assert.False(t, d.Has(6))
	assert.Equal(t, core.Days(0b1000000), d.Toggle(3))
	for i := range core.DaysPerWeek {
		assert.True(t, core.EveryDay.Has(i))
	}
}

func TestWeekly_Next(t *testing.T) {
	const mon, wed, sun = 0b1000000, 0b0010000, 0b0000001
	// 14 Dec 2026 is a Monday.
	at := func(day, h, m int) time.Time { return time.Date(2026, 12, day, h, m, 0, 0, clock.SGT) }
	for name, tt := range map[string]struct {
		days   core.Days
		minute int
		after  time.Time
		want   time.Time
	}{
		"later today":                   {mon | wed, 540, at(14, 8, 59), at(14, 9, 0)},
		"exactly now counts as passed":  {mon | wed, 540, at(14, 9, 0), at(16, 9, 0)},
		"over the end of the week":      {mon | wed, 540, at(16, 10, 0), at(21, 9, 0)},
		"same day next week":            {mon, 540, at(14, 9, 0), at(21, 9, 0)},
		"Sunday to Sunday":              {sun, 0, at(20, 0, 0), at(27, 0, 0)},
		"just after midnight, tomorrow": {core.EveryDay, 10, at(14, 23, 50), at(15, 0, 10)},
		"over the end of the year":      {mon, 540, at(31, 12, 0), time.Date(2027, 1, 4, 9, 0, 0, 0, clock.SGT)},
		"no day":                        {0, 540, at(14, 8, 0), time.Time{}},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tt.want, core.Weekly{Days: tt.days, Minute: tt.minute}.Next(tt.after))
		})
	}
}
