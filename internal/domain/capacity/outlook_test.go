package capacity_test

import (
	"testing"

	"github.com/claudioed/seller-inbound/internal/domain/capacity"
)

func TestExpectedDm3IsTheRoundedMeanOfTheMonthsThatHaveARow(t *testing.T) {
	for name, tc := range map[string]struct {
		history []int64
		want    int64
		ok      bool
	}{
		"no history":           {nil, 0, false},
		"one month":            {[]int64{70}, 70, true},
		"two months":           {[]int64{100, 200}, 150, true},
		"half rounds up":       {[]int64{1, 2}, 2, true},
		"below half rounds":    {[]int64{1, 1, 2}, 1, true},
		"a zero row counts":    {[]int64{0, 100}, 50, true},
		"three months":         {[]int64{10, 20, 31}, 20, true},
		"just above the third": {[]int64{10, 10, 12}, 11, true},
	} {
		got, ok := capacity.ExpectedDm3(tc.history)
		if got != tc.want || ok != tc.ok {
			t.Errorf("%s: ExpectedDm3(%v) = %d, %v; want %d, %v", name, tc.history, got, ok, tc.want, tc.ok)
		}
	}
}

func TestMonthPlusCrossesYears(t *testing.T) {
	for _, tc := range []struct {
		month string
		n     int
		want  string
	}{
		{"2026-10", 0, "2026-10"}, {"2026-10", 1, "2026-11"}, {"2026-12", 1, "2027-01"}, {"2026-11", 2, "2027-01"},
		{"2026-01", -1, "2025-12"}, {"2026-10", -3, "2026-07"},
	} {
		if got := capacity.MonthPlus(tc.month, tc.n); got != tc.want {
			t.Errorf("MonthPlus(%s, %d) = %s, want %s", tc.month, tc.n, got, tc.want)
		}
	}
}

func TestHeadroomNeedsBothSides(t *testing.T) {
	limit, expected := int64(1000), int64(150)
	if h, ok := capacity.Headroom(&limit, &expected); !ok || h != 850 {
		t.Fatalf("headroom = %d, %v, want 850", h, ok)
	}
	over := int64(1200)
	if h, ok := capacity.Headroom(&limit, &over); !ok || h != -200 {
		t.Fatalf("headroom over the limit = %d, %v, want -200", h, ok)
	}
	if _, ok := capacity.Headroom(nil, &expected); ok {
		t.Fatal("no limit: no headroom")
	}
	if _, ok := capacity.Headroom(&limit, nil); ok {
		t.Fatal("no history: no headroom")
	}
}
