package salon

import (
	"testing"
	"time"
)

func TestCalculateFrozenDays(t *testing.T) {
	start := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	if got := CalculateFrozenDays(start, start.Add(45*24*time.Hour)); got != 45 {
		t.Fatalf("expected 45 frozen days, got %d", got)
	}
	if got := CalculateFrozenDays(start, start.Add(-5*time.Hour)); got != 0 {
		t.Fatalf("expected 0 when now < frozenAt, got %d", got)
	}
}
