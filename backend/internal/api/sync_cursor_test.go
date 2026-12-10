package api

import "testing"

func TestNextSyncCursor(t *testing.T) {
	cases := []struct {
		name      string
		start     int64
		since     int64
		truncated []int64
		want      int64
	}{
		{"no page truncated", 1000, 0, nil, 1000},
		{"lowest truncated page wins", 1000, 0, []int64{500, 600}, 500},
		{"never moves backwards", 1000, 650, []int64{400}, 650},
		{"single truncated page", 1000, 0, []int64{700}, 700},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := nextSyncCursor(tc.start, tc.since, tc.truncated); got != tc.want {
				t.Fatalf("nextSyncCursor() = %d, want %d", got, tc.want)
			}
		})
	}
}
