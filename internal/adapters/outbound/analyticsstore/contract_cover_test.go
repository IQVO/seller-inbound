package analyticsstore_test

import (
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/analytics/report"
)

func (d *seeder) cover(seller, item string, low bool, at time.Time) {
	d.apply(report.Event{Kind: report.KindSellerItemCoverChanged, SellerID: seller, CatalogItemID: item, Low: low, CoverBackDays: 5, CoverFwdDays: 4,
		ForwardBasis: "FORECAST", ThresholdDays: 28, OccurredAt: at})
}

// contractCoverDays: per UTC day with an event, the latest state of every
// (seller, item) up to the end of that day, and how many of them are low.
func contractCoverDays(t *testing.T, s store) {
	if got, err := s.CoverDays(ctx, fullRange); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("an empty store: %#v %v, want empty non-nil", got, err)
	}
	d := &seeder{t: t, s: s}
	d.cover("sel-c", "itm-1", true, nov2.Add(9*time.Hour))  // before the range: still counts on later days
	d.cover("sel-a", "itm-1", true, nov3.Add(2*time.Hour))  // day 1
	d.cover("sel-a", "itm-1", false, nov4.Add(1*time.Hour)) // day 2: recovers
	d.cover("sel-b", "itm-1", true, nov4.Add(3*time.Hour))  // day 2
	d.cover("sel-a", "itm-2", true, nov4.Add(23*time.Hour)) // day 2, late
	d.cover("sel-d", "itm-9", true, nov4.Add(24*time.Hour)) // the exclusive end: out of the range, and after day 2
	got, err := s.CoverDays(ctx, fullRange)
	if err != nil {
		t.Fatal(err)
	}
	want := []report.DayCover{{Day: nov3, Assessed: 2, Low: 2}, {Day: nov4, Assessed: 4, Low: 3}}
	if len(got) != len(want) {
		t.Fatalf("days = %+v, want %+v", got, want)
	}
	for i := range want {
		if !got[i].Day.Equal(want[i].Day) || got[i].Assessed != want[i].Assessed || got[i].Low != want[i].Low {
			t.Fatalf("day %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func contractCoverRejected(t *testing.T, s store) {
	d := &seeder{t: t, s: s}
	before, _ := s.LastEventAt(ctx)
	bad := report.Event{Kind: report.KindSellerItemCoverChanged, EventID: "evt-bad", SubjectID: "x", At: nov3, OccurredAt: nov3, SellerID: "sel-a",
		CatalogItemID: "itm-1", ForwardBasis: "GUESS", ThresholdDays: 28}
	if applied, err := s.Apply(ctx, bad); applied || err == nil {
		t.Fatalf("applied=%v err=%v, want a rejection", applied, err)
	}
	if after, _ := s.LastEventAt(ctx); (before == nil) != (after == nil) {
		t.Fatal("a rejected cover event left a trace")
	}
	_ = d
}
