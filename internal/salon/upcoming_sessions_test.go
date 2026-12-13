package salon

import "testing"

func TestParseHHMMMinutes(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"09:00", 540},
		{"14:30", 870},
		{"00:00", 0},
		{"23:59", 1439},
		{"", -1},
		{"9:00", -1},
		{"24:00", -1},
		{"12:60", -1},
		{"ab:cd", -1},
	}
	for _, tc := range cases {
		if got := parseHHMMMinutes(tc.in); got != tc.want {
			t.Errorf("parseHHMMMinutes(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
}
