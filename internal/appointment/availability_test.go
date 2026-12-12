package appointment

import (
	"testing"
	"time"
)

func TestCalculateSlots_RespectsBufferAndBusyBlocks(t *testing.T) {
	loc := time.FixedZone("TRT", 3*3600)
	day := func(h, m int) time.Time {
		return time.Date(2026, 12, 10, h, m, 0, 0, loc)
	}

	windowStart := day(9, 0)
	windowEnd := day(12, 0)
	now := day(8, 0)

	// Existing appointment: 10:00 - 10:45 + 15m buffer -> blocked until 11:00.
	busy := []TimeBlock{
		{StartAt: day(10, 0), BlockedUntil: day(11, 0)},
	}

	// Service: 45m duration + 15m buffer, 30m steps.
	slots := CalculateSlots(windowStart, windowEnd, now, 45, 15, 30, busy, loc)

	// Candidate starts:
	// 09:00 -> [09:00, 10:00) OK (touches 10:00 without overlapping)
	// 09:30 -> [09:30, 10:30) CONFLICT
	// 10:00 -> [10:00, 11:00) CONFLICT
	// 10:30 -> [10:30, 11:30) CONFLICT
	// 11:00 -> [11:00, 12:00) OK (end 11:45 <= 12:00)
	// 11:30 -> end 12:15 > 12:00 STOP
	want := []string{"09:00", "11:00"}
	if len(slots) != len(want) {
		t.Fatalf("expected %d slots (%v), got %d (%+v)", len(want), want, len(slots), slots)
	}
	for i, w := range want {
		if slots[i].LocalStart != w {
			t.Fatalf("slot[%d]: got %s, want %s", i, slots[i].LocalStart, w)
		}
	}
}

func TestCalculateSlots_SkipsPastTimes(t *testing.T) {
	loc := time.FixedZone("TRT", 3*3600)
	day := func(h, m int) time.Time {
		return time.Date(2026, 12, 10, h, m, 0, 0, loc)
	}

	// Current time is 10:40 -> only slots >= 10:40 should be offered.
	slots := CalculateSlots(day(9, 0), day(12, 0), day(10, 40), 30, 0, 30, nil, loc)
	if len(slots) != 2 || slots[0].LocalStart != "11:00" || slots[1].LocalStart != "11:30" {
		t.Fatalf("expected [11:00, 11:30], got %+v", slots)
	}
}
