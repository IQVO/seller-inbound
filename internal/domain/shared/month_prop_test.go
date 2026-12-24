package shared

import (
	"testing"
	"time"

	"pgregory.net/rapid"
)

// TestMonthKeyProp: the key of any instant is a valid month key, is UTC, and ValidMonth agrees with an independent
// parse of "YYYY-MM" for every string.
func TestMonthKeyProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		at := time.Unix(rapid.Int64Range(-62135596800, 253402300799).Draw(t, "unix"), 0).In(time.FixedZone("z", rapid.IntRange(-12, 14).Draw(t, "zone")*3600))
		key := MonthOf(at)
		if !ValidMonth(key) {
			t.Fatalf("MonthOf(%v) = %q is not a valid month", at, key)
		}
		if got, err := time.Parse("2006-01", key); err != nil || got.Year() != at.UTC().Year() || got.Month() != at.UTC().Month() {
			t.Fatalf("MonthOf(%v) = %q parses to %v %v", at, key, got, err)
		}
		s := rapid.OneOf(rapid.String(), rapid.StringMatching(`[0-9]{4}-[0-9]{2}`), rapid.StringMatching(`[0-9]{4}-(0[1-9]|1[0-2])`)).Draw(t, "s")
		want := false
		if got, err := time.Parse("2006-01", s); err == nil && len(s) == 7 && got.Format("2006-01") == s {
			want = true
		}
		if ValidMonth(s) != want {
			t.Fatalf("ValidMonth(%q) = %v, want %v", s, !want, want)
		}
	})
}
