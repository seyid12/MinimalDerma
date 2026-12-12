package salon

import (
	"encoding/json"
	"testing"
)

func TestTrackingFormTypeForService(t *testing.T) {
	if got := TrackingFormTypeForService("laser_epilation", "Alexandrite"); got != "laser_tracking" {
		t.Fatalf("expected laser_tracking, got %q", got)
	}
	if got := TrackingFormTypeForService("skin_care", "Hydrafacial"); got != "skincare_tracking" {
		t.Fatalf("expected skincare_tracking, got %q", got)
	}
	if got := TrackingFormTypeForService("classic_beauty", "Medikal Cilt Bakımı"); got != "skincare_tracking" {
		t.Fatalf("expected skincare_tracking from name, got %q", got)
	}
	if got := TrackingFormTypeForService("nail_care", "Manikür"); got != "" {
		t.Fatalf("expected empty for nail_care, got %q", got)
	}
}

func TestApplySessionToLaserTrackingPayload(t *testing.T) {
	initial := json.RawMessage(`{"skin_type":"Tip III","zone_satisfaction":{"ALT BACAK":"memnun"}}`)
	updated, ok := ApplySessionToTrackingPayload(
		"laser_tracking",
		initial,
		2,
		"2026-12-12",
		"Alexandrite Lazer",
		"14J",
		[]string{"Tam Bacak", "Koltuk Altı"},
	)
	if !ok {
		t.Fatal("expected laser payload updated")
	}

	var p struct {
		SkinType         string              `json:"skin_type"`
		FirstSessionDate string              `json:"first_session_date"`
		LastSessionDate  string              `json:"last_session_date"`
		SessionDates     []string            `json:"session_dates"`
		Cells            map[string][]string `json:"cells"`
		ZoneSatisfaction map[string]string   `json:"zone_satisfaction"`
	}
	if err := json.Unmarshal(updated, &p); err != nil {
		t.Fatalf("unmarshal updated: %v", err)
	}
	if p.SkinType != "Tip III" || p.ZoneSatisfaction["ALT BACAK"] != "memnun" {
		t.Fatalf("existing fields lost: %+v", p)
	}
	if p.FirstSessionDate != "2026-12-12" || p.LastSessionDate != "2026-12-12" {
		t.Fatalf("unexpected first/last dates: %s / %s", p.FirstSessionDate, p.LastSessionDate)
	}
	if len(p.SessionDates) != 12 || p.SessionDates[1] != "2026-12-12" {
		t.Fatalf("expected 2nd session date populated, got %+v", p.SessionDates)
	}
	if p.Cells["ALT BACAK"][1] != "14J" || p.Cells["ÜST BACAK"][1] != "14J" || p.Cells["KOL ALTI"][1] != "14J" {
		t.Fatalf("expected mapped laser zones marked, got alt=%q ust=%q kol=%q",
			p.Cells["ALT BACAK"][1], p.Cells["ÜST BACAK"][1], p.Cells["KOL ALTI"][1])
	}
}

func TestApplySessionToSkincareTrackingPayload(t *testing.T) {
	updated, ok := ApplySessionToTrackingPayload(
		"skincare_tracking",
		json.RawMessage(`{"satisfaction":"memnun"}`),
		1,
		"2026-12-12",
		"Hydrafacial",
		"Nem dengesi iyi",
		nil,
	)
	if !ok {
		t.Fatal("expected skincare payload updated")
	}

	var p struct {
		Satisfaction string              `json:"satisfaction"`
		Rows         []map[string]string `json:"rows"`
	}
	// Rows contain int session_no too, so decode loosely:
	var raw map[string]any
	if err := json.Unmarshal(updated, &raw); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if raw["satisfaction"] != "memnun" {
		t.Fatalf("expected satisfaction preserved, got %v", raw["satisfaction"])
	}
	rows, _ := raw["rows"].([]any)
	if len(rows) != 11 {
		t.Fatalf("expected 11 rows, got %d", len(rows))
	}
	r0 := rows[0].(map[string]any)
	if r0["date"] != "2026-12-12" || r0["protocol"] != "Hydrafacial" || r0["analysis"] != "Nem dengesi iyi" {
		t.Fatalf("unexpected row 0: %+v", r0)
	}
	_ = p
}
