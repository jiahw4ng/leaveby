package transitdata_test

import (
	"testing"
	"time"

	"github.com/jiahw4ng/leaveby/internal/clock"
)

func mustSGT(t *testing.T) time.Time {
	t.Helper()
	return time.Date(2026, 12, 17, 10, 0, 0, 0, clock.SGT)
}
