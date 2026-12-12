package salon

import (
	"encoding/json"
	"strings"
)

var laserFormZones = []string{
	"YÜZ", "BIYIK", "KOL ALTI", "GENİTAL", "ALT KOL", "ÜST KOL",
	"ALT BACAK", "ÜST BACAK", "GÖBEK", "BEL", "KALÇA", "ENSE",
	"GÖĞÜS UCU", "SIRT", "OMUZ",
}

// TrackingFormTypeForService resolves which session tracking form corresponds to a service.
func TrackingFormTypeForService(category, serviceName string) string {
	cat := strings.ToLower(strings.TrimSpace(category))
	if cat == "laser_epilation" {
		return "laser_tracking"
	}
	if cat == "skin_care" {
		return "skincare_tracking"
	}

	low := turkishLower(serviceName)
	for _, kw := range []string{"lazer", "epilasyon", "alex", "diode", "buz"} {
		if strings.Contains(low, kw) {
			return "laser_tracking"
		}
	}
	for _, kw := range []string{"cilt", "bakım", "bakim", "hydra", "peeling", "dermapen", "aquapeel"} {
		if strings.Contains(low, kw) {
			return "skincare_tracking"
		}
	}
	return ""
}

func turkishLower(s string) string {
	r := strings.NewReplacer("İ", "i", "I", "ı", "Ş", "ş", "Ğ", "ğ", "Ü", "ü", "Ö", "ö", "Ç", "ç")
	return strings.ToLower(r.Replace(strings.TrimSpace(s)))
}

// MapZoneNamesToLaserRows maps Turkish salon zone names (e.g., "Tam Bacak", "Koltuk Altı")
// onto canonical rows of the 15-zone Laser Epilation Tracking Form.
func MapZoneNamesToLaserRows(zoneNames []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0)
	add := func(z string) {
		if !seen[z] {
			seen[z] = true
			out = append(out, z)
		}
	}

	for _, raw := range zoneNames {
		low := turkishLower(raw)
		if low == "" {
			continue
		}
		switch {
		case strings.Contains(low, "tüm vücut") || strings.Contains(low, "tum vucut"):
			for _, z := range []string{"KOL ALTI", "GENİTAL", "ALT KOL", "ÜST KOL", "ALT BACAK", "ÜST BACAK"} {
				add(z)
			}
		case strings.Contains(low, "tam bacak") || strings.Contains(low, "tüm bacak"):
			add("ALT BACAK")
			add("ÜST BACAK")
		case strings.Contains(low, "yarım bacak") || strings.Contains(low, "alt bacak"):
			add("ALT BACAK")
		case strings.Contains(low, "üst bacak") || strings.Contains(low, "ust bacak"):
			add("ÜST BACAK")
		case strings.Contains(low, "tüm kol") || strings.Contains(low, "tam kol"):
			add("ALT KOL")
			add("ÜST KOL")
		case strings.Contains(low, "yarım kol") || strings.Contains(low, "alt kol"):
			add("ALT KOL")
		case strings.Contains(low, "üst kol") || strings.Contains(low, "ust kol"):
			add("ÜST KOL")
		case strings.Contains(low, "koltuk") || strings.Contains(low, "kol altı") || strings.Contains(low, "kol alti"):
			add("KOL ALTI")
		case strings.Contains(low, "genital") || strings.Contains(low, "bikini"):
			add("GENİTAL")
		case strings.Contains(low, "bıyık") || strings.Contains(low, "biyik"):
			add("BIYIK")
		case strings.Contains(low, "yüz") || strings.Contains(low, "yuz") || strings.Contains(low, "çene") || strings.Contains(low, "cene") || strings.Contains(low, "favori"):
			add("YÜZ")
		case strings.Contains(low, "göbek") || strings.Contains(low, "gobek") || strings.Contains(low, "karın") || strings.Contains(low, "karin"):
			add("GÖBEK")
			if strings.Contains(low, "bel") {
				add("BEL")
			}
		case strings.Contains(low, "bel"):
			add("BEL")
		case strings.Contains(low, "kalça") || strings.Contains(low, "kalca"):
			add("KALÇA")
		case strings.Contains(low, "ense"):
			add("ENSE")
		case strings.Contains(low, "göğüs") || strings.Contains(low, "gogus"):
			add("GÖĞÜS UCU")
		case strings.Contains(low, "sırt") || strings.Contains(low, "sirt"):
			add("SIRT")
		case strings.Contains(low, "omuz"):
			add("OMUZ")
		}
	}
	return out
}

// ApplySessionToTrackingPayload merges an attended session's date (and zones/note)
// into a skincare_tracking or laser_tracking JSON payload without overwriting manual entries.
func ApplySessionToTrackingPayload(
	formType string,
	existingPayload json.RawMessage,
	sessionNo int,
	sessionDate, serviceName, note string,
	zoneNames []string,
) (json.RawMessage, bool) {
	if formType != "laser_tracking" && formType != "skincare_tracking" {
		return existingPayload, false
	}
	if strings.TrimSpace(sessionDate) == "" || sessionNo <= 0 {
		return existingPayload, false
	}

	payload := map[string]any{}
	if len(existingPayload) > 0 {
		_ = json.Unmarshal(existingPayload, &payload)
	}
	if payload == nil {
		payload = map[string]any{}
	}

	if curFirst, _ := payload["first_session_date"].(string); strings.TrimSpace(curFirst) == "" {
		payload["first_session_date"] = sessionDate
	}
	payload["last_session_date"] = sessionDate

	idx := sessionNo - 1
	if formType == "laser_tracking" {
		if idx < 0 || idx >= 12 {
			return existingPayload, false
		}
		dates := make([]string, 12)
		if rawDates, ok := payload["session_dates"].([]any); ok {
			for i := 0; i < len(rawDates) && i < 12; i++ {
				if s, ok := rawDates[i].(string); ok {
					dates[i] = s
				}
			}
		}
		dates[idx] = sessionDate
		payload["session_dates"] = dates

		cells := map[string][]string{}
		if rawCells, ok := payload["cells"].(map[string]any); ok {
			for k, v := range rawCells {
				arr := make([]string, 12)
				if list, ok := v.([]any); ok {
					for i := 0; i < len(list) && i < 12; i++ {
						if s, ok := list[i].(string); ok {
							arr[i] = s
						}
					}
				}
				cells[k] = arr
			}
		}
		for _, z := range laserFormZones {
			if _, ok := cells[z]; !ok {
				cells[z] = make([]string, 12)
			}
		}

		mark := "✓"
		trimmedNote := strings.TrimSpace(note)
		if trimmedNote != "" && len([]rune(trimmedNote)) <= 12 {
			mark = trimmedNote
		}
		for _, z := range MapZoneNamesToLaserRows(zoneNames) {
			if row, ok := cells[z]; ok && strings.TrimSpace(row[idx]) == "" {
				row[idx] = mark
				cells[z] = row
			}
		}
		payload["cells"] = cells
	} else if formType == "skincare_tracking" {
		if idx < 0 || idx >= 11 {
			return existingPayload, false
		}
		rows := make([]map[string]any, 11)
		for i := 0; i < 11; i++ {
			rows[i] = map[string]any{
				"session_no":  i + 1,
				"date":        "",
				"protocol":    "",
				"products":    "",
				"analysis":    "",
				"reaction":    "",
				"home_care":   "",
				"next_plan":   "",
				"esthetician": "",
				"sign_note":   "",
			}
		}
		if rawRows, ok := payload["rows"].([]any); ok {
			for i := 0; i < len(rawRows) && i < 11; i++ {
				if m, ok := rawRows[i].(map[string]any); ok {
					for k, v := range m {
						rows[i][k] = v
					}
				}
			}
		}
		rows[idx]["date"] = sessionDate
		if curProto, _ := rows[idx]["protocol"].(string); strings.TrimSpace(curProto) == "" && strings.TrimSpace(serviceName) != "" {
			rows[idx]["protocol"] = strings.TrimSpace(serviceName)
		}
		if curAnalysis, _ := rows[idx]["analysis"].(string); strings.TrimSpace(curAnalysis) == "" && strings.TrimSpace(note) != "" {
			rows[idx]["analysis"] = strings.TrimSpace(note)
		}
		payload["rows"] = rows
	}

	out, err := json.Marshal(payload)
	if err != nil {
		return existingPayload, false
	}
	return out, true
}
