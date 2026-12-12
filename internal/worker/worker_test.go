package worker

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestBuildIdempotencyKey(t *testing.T) {
	id := uuid.MustParse("aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee")
	got := BuildIdempotencyKey(id, ReminderKind24h, "whatsapp")
	want := "apt:aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee:reminder_24h:whatsapp"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestBackoffDuration(t *testing.T) {
	if got := BackoffDuration(1); got != 15*time.Second {
		t.Fatalf("attempt 1: got %v, want 15s", got)
	}
	if got := BackoffDuration(2); got != 30*time.Second {
		t.Fatalf("attempt 2: got %v, want 30s", got)
	}
	if got := BackoffDuration(3); got != 60*time.Second {
		t.Fatalf("attempt 3: got %v, want 60s", got)
	}
	if got := BackoffDuration(20); got != 30*time.Minute {
		t.Fatalf("cap: got %v, want 30m", got)
	}
}

func TestFormatInTimezone(t *testing.T) {
	utc := time.Date(2026, 12, 6, 11, 30, 0, 0, time.UTC)
	got := formatInTimezone(utc, "Europe/Istanbul")
	if got != "06.12.2026 14:30" {
		t.Fatalf("got %q, want 06.12.2026 14:30", got)
	}
}
