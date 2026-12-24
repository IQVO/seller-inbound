package report_test

import (
	"errors"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/analytics/report"
)

func choiceEvent() report.Event {
	bps := 8750
	return report.Event{Kind: report.KindInboundPlacementConfirmed, EventID: "e-1", At: time.Unix(10, 0), SubjectID: "pln-1", SellerID: "s-1",
		OccurredAt: time.Unix(5, 0), OptionKind: "OPTIMIZED_SPLIT", EffortBand: "MEDIUM", CoverageBps: &bps, Rehomed: true}
}

func TestAPlacementChoiceValidates(t *testing.T) {
	if err := choiceEvent().Validate(); err != nil {
		t.Fatal(err)
	}
	zero, full, over, neg := 0, 10000, 10001, -1
	for name, mutate := range map[string]func(*report.Event){
		"no seller":         func(e *report.Event) { e.SellerID = "" },
		"no kind":           func(e *report.Event) { e.OptionKind = "" },
		"an unknown kind":   func(e *report.Event) { e.OptionKind = "GUESS" },
		"no band":           func(e *report.Event) { e.EffortBand = "" },
		"an unknown band":   func(e *report.Event) { e.EffortBand = "EXTREME" },
		"coverage too high": func(e *report.Event) { e.CoverageBps = &over },
		"negative coverage": func(e *report.Event) { e.CoverageBps = &neg },
	} {
		e := choiceEvent()
		mutate(&e)
		if err := e.Validate(); !errors.Is(err, report.ErrInvalidEvent) {
			t.Errorf("%s: err = %v, want ErrInvalidEvent", name, err)
		}
	}
	for name, mutate := range map[string]func(*report.Event){
		"no coverage":   func(e *report.Event) { e.CoverageBps = nil },
		"zero coverage": func(e *report.Event) { e.CoverageBps = &zero },
		"full coverage": func(e *report.Event) { e.CoverageBps = &full },
		"a current":     func(e *report.Event) { e.OptionKind = "CURRENT" },
		"a best single": func(e *report.Event) { e.OptionKind = "BEST_SINGLE" },
		"a low band":    func(e *report.Event) { e.EffortBand = "LOW" },
		"a high band":   func(e *report.Event) { e.EffortBand = "HIGH" },
	} {
		e := choiceEvent()
		mutate(&e)
		if err := e.Validate(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestWithChoicesAddsTheCountsShareAndMeanCoverage(t *testing.T) {
	d1 := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	d2, d3 := d1.AddDate(0, 0, 1), d1.AddDate(0, 0, 2)
	rows := []report.PerformanceRow{{Day: d1, PlansConfirmed: 2, ReceivedByItem: []report.ReceivedItem{}}, {Day: d3, ReceivedByItem: []report.ReceivedItem{}}}
	got := report.WithChoices(rows, []report.DayChoices{
		{Day: d1, Choices: 3, Optimized: 1, CoverageSum: 20000, CoverageCount: 3},
		{Day: d2, Choices: 2, Optimized: 2},
	})
	if len(got) != 3 {
		t.Fatalf("rows = %d, want 3 (a day only the choices know appears)", len(got))
	}
	wantChoices(t, got[0], 3, 1, ptr(0.3333), ptr(6666.67))
	if got[0].PlansConfirmed != 2 || !got[1].Day.Equal(d2) || got[1].ReceivedByItem == nil {
		t.Fatalf("the other facts of the day must survive: %+v %+v", got[0], got[1])
	}
	wantChoices(t, got[1], 2, 2, ptr(1.0), nil)
	wantChoices(t, got[2], 0, 0, nil, nil)
}

func ptr(f float64) *float64 { return &f }

func wantChoices(t *testing.T, r report.PerformanceRow, choices, optimized int, share, mean *float64) {
	t.Helper()
	if r.PlacementChoices != choices || r.OptimizedSplitChoices != optimized || !sameFloat(r.OptimizedSplitShare, share) || !sameFloat(r.MeanForecastCoverageBps, mean) {
		t.Fatalf("day %v = %+v, want %d/%d share %v mean %v", r.Day, r, choices, optimized, share, mean)
	}
}

func sameFloat(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func TestWithChoicesOfNothingKeepsTheRows(t *testing.T) {
	if got := report.WithChoices(nil, nil); got == nil || len(got) != 0 {
		t.Fatalf("got %v, want empty non-nil", got)
	}
	d := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	got := report.WithChoices([]report.PerformanceRow{{Day: d}}, nil)
	if len(got) != 1 || got[0].OptimizedSplitShare != nil || got[0].PlacementChoices != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestADayWithoutAnyChoiceHasNoShareAndNoMean(t *testing.T) {
	d := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	got := report.WithChoices(nil, []report.DayChoices{{Day: d}})
	if len(got) != 1 {
		t.Fatalf("rows = %d", len(got))
	}
	wantChoices(t, got[0], 0, 0, nil, nil)
}
