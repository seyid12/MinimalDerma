package salon

import "testing"

func TestNormalizeAndMarshalZoneNames(t *testing.T) {
	got := normalizeZoneNames([]string{" Tam Bacak ", "", "Koltuk Altı", "tam bacak", "Genital"})
	if len(got) != 3 || got[0] != "Tam Bacak" || got[1] != "Koltuk Altı" || got[2] != "Genital" {
		t.Fatalf("unexpected normalized zones: %v", got)
	}

	raw := marshalZoneNames(got)
	roundTrip := unmarshalZoneNames(raw)
	if len(roundTrip) != 3 || roundTrip[2] != "Genital" {
		t.Fatalf("unexpected zone JSON round-trip: %v", roundTrip)
	}

	if len(defaultLaserZonePresets) != 14 {
		t.Fatalf("expected 14 default laser zone presets, got %d", len(defaultLaserZonePresets))
	}
	if !ValidServiceCategories["laser_epilation"] || !ValidServiceCategories["nail_care"] || ValidServiceCategories["unknown"] {
		t.Fatalf("service category map validation failed")
	}
}
