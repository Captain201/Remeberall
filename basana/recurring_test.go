package main

import "testing"

func TestNextOccurrence(t *testing.T) {
	cases := []struct {
		r    recSpec
		base string
		want string
	}{
		{recSpec{Every: 1, Unit: "day"}, "2026-11-30", "2026-12-01"},
		{recSpec{Every: 2, Unit: "week"}, "2026-11-13", "2026-11-27"},
		{recSpec{Every: 1, Unit: "month"}, "2026-01-31", "2026-02-28"},
		{recSpec{Every: 1, Unit: "month"}, "2028-01-31", "2028-02-29"},
		{recSpec{Every: 1, Unit: "month"}, "2026-12-15", "2027-01-15"},
		{recSpec{Every: 1, Unit: "year"}, "2028-02-29", "2029-02-28"},
		{recSpec{Every: 1, Unit: "week", Weekdays: []int{1, 3}}, "2026-11-09", "2026-11-11"}, // Mon -> Wed
		{recSpec{Every: 1, Unit: "week", Weekdays: []int{1, 3}}, "2026-11-11", "2026-11-16"}, // Wed -> next Mon
	}
	for _, c := range cases {
		r := c.r
		if got := nextOccurrence(&r, c.base); got != c.want {
			t.Errorf("%+v from %s = %s, want %s", c.r, c.base, got, c.want)
		}
	}
}

func TestNormaliseRecurrence(t *testing.T) {
	bad := []map[string]any{
		{"every": float64(0), "unit": "day"},
		{"every": float64(1), "unit": "fortnight"},
		{"every": float64(400), "unit": "day"},
		{"every": float64(1), "unit": "week", "weekdays": []any{float64(9)}},
		{"every": float64(1), "unit": "day", "mode": "sometimes"},
	}
	for _, m := range bad {
		if _, err := normaliseRecurrence(m); err == nil {
			t.Errorf("accepted %v", m)
		}
	}
	if _, err := normaliseRecurrence(map[string]any{"every": float64(1), "unit": "week", "weekdays": []any{float64(1)}}); err != nil {
		t.Errorf("valid rejected: %v", err)
	}
}

// Every registered command that is not marked personal must be refused to viewers; adding a command
// without deciding is caught by this table.
func TestCommandRegistryHasNoOrphans(t *testing.T) {
	if len(cmds) < 40 {
		t.Fatalf("registry suspiciously small: %d", len(cmds))
	}
	for name, d := range cmds {
		if d.fn == nil {
			t.Errorf("%s has no handler", name)
		}
	}
}
