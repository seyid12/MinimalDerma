package salon

import (
	"testing"
	"time"
)

func TestComputeDaysUntilBirthday(t *testing.T) {
	today := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

	if got := computeDaysUntilBirthday(12, 28, today); got != 0 {
		t.Fatalf("expected 0 days for same-day birthday, got %d", got)
	}
	if got := computeDaysUntilBirthday(12, 31, today); got != 3 {
		t.Fatalf("expected 3 days until Dec 31, got %d", got)
	}
	// Year wraparound: Dec 28 -> Jan 2 = 5 days
	if got := computeDaysUntilBirthday(1, 2, today); got != 5 {
		t.Fatalf("expected 5 days across year boundary, got %d", got)
	}
	// Leap day on non-leap year 2027 maps cleanly to Feb 28
	febToday := time.Date(2027, 2, 25, 0, 0, 0, 0, time.UTC)
	if got := computeDaysUntilBirthday(2, 29, febToday); got != 3 {
		t.Fatalf("expected 3 days for Feb 29 birthday in non-leap year, got %d", got)
	}
}

func TestNormalizeMedicalFlags(t *testing.T) {
	got := normalizeMedicalFlags([]string{" Alerji ", "alerji", "", "Gebelik / Emzirme", "Roaccutane"})
	if len(got) != 3 || got[0] != "Alerji" || got[1] != "Gebelik / Emzirme" || got[2] != "Roaccutane" {
		t.Fatalf("unexpected normalized flags: %#v", got)
	}
}
