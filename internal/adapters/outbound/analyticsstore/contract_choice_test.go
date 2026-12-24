package analyticsstore_test

import (
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/analytics/report"
)

func (d *seeder) choice(plan, kind string, bps *int, at time.Time) {
	d.apply(report.Event{Kind: report.KindInboundPlacementConfirmed, SubjectID: plan, SellerID: "sel-a", OptionKind: kind, EffortBand: "LOW",
		CoverageBps: bps, Rehomed: kind != "CURRENT", OccurredAt: at})
}

// contractPlacementChoices: per UTC day with a choice in the range, how many,
// how many of the optimized split, and the coverage sum and count of the
// choices that carry one.
func contractPlacementChoices(t *testing.T, s store) {
	if got, err := s.ChoiceDays(ctx, fullRange); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("an empty store: %#v %v, want empty non-nil", got, err)
	}
	d := &seeder{t: t, s: s}
	a, b := 8000, 4000
	d.choice("pln-1", "OPTIMIZED_SPLIT", &a, nov3.Add(2*time.Hour))
	d.choice("pln-2", "CURRENT", &b, nov3.Add(3*time.Hour))
	d.choice("pln-3", "BEST_SINGLE", nil, nov3.Add(4*time.Hour))
	d.choice("pln-4", "OPTIMIZED_SPLIT", nil, nov4.Add(1*time.Hour))
	d.choice("pln-5", "OPTIMIZED_SPLIT", &a, nov4.Add(24*time.Hour)) // the exclusive end
	d.choice("pln-6", "CURRENT", &a, nov2.Add(1*time.Hour))          // before the range
	got, err := s.ChoiceDays(ctx, fullRange)
	if err != nil {
		t.Fatal(err)
	}
	want := []report.DayChoices{{Day: nov3, Choices: 3, Optimized: 1, CoverageSum: 12000, CoverageCount: 2}, {Day: nov4, Choices: 1, Optimized: 1}}
	if len(got) != len(want) {
		t.Fatalf("days = %+v, want %+v", got, want)
	}
	for i := range want {
		if !got[i].Day.Equal(want[i].Day) || got[i].Choices != want[i].Choices || got[i].Optimized != want[i].Optimized ||
			got[i].CoverageSum != want[i].CoverageSum || got[i].CoverageCount != want[i].CoverageCount {
			t.Fatalf("day %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func contractChoiceRejected(t *testing.T, s store) {
	before, _ := s.LastEventAt(ctx)
	bad := report.Event{Kind: report.KindInboundPlacementConfirmed, EventID: "evt-bad", SubjectID: "pln-1", At: nov3, OccurredAt: nov3, SellerID: "sel-a",
		OptionKind: "GUESS", EffortBand: "LOW"}
	if applied, err := s.Apply(ctx, bad); applied || err == nil {
		t.Fatalf("applied=%v err=%v, want a rejection", applied, err)
	}
	if after, _ := s.LastEventAt(ctx); (before == nil) != (after == nil) {
		t.Fatal("a rejected choice left a trace")
	}
}
