package report_test

import (
	"errors"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/analytics/report"
)

func coverEvent() report.Event {
	return report.Event{Kind: report.KindSellerItemCoverChanged, EventID: "e-1", At: time.Unix(10, 0), SubjectID: "s-1", SellerID: "s-1",
		OccurredAt: time.Unix(5, 0), CatalogItemID: "i-1", Low: true, CoverBackDays: 5, CoverFwdDays: 4, ForwardBasis: "FORECAST", ThresholdDays: 28}
}

func TestACoverEventValidates(t *testing.T) {
	if err := coverEvent().Validate(); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*report.Event){
		"no item":            func(e *report.Event) { e.CatalogItemID = "" },
		"no seller":          func(e *report.Event) { e.SellerID = "" },
		"an unknown basis":   func(e *report.Event) { e.ForwardBasis = "GUESS" },
		"no basis":           func(e *report.Event) { e.ForwardBasis = "" },
		"a zero threshold":   func(e *report.Event) { e.ThresholdDays = 0 },
		"negative cover":     func(e *report.Event) { e.CoverBackDays = -1 },
		"negative fwd cover": func(e *report.Event) { e.CoverFwdDays = -0.5 },
	} {
		e := coverEvent()
		mutate(&e)
		if err := e.Validate(); !errors.Is(err, report.ErrInvalidEvent) {
			t.Errorf("%s: err = %v, want ErrInvalidEvent", name, err)
		}
	}
	e := coverEvent()
	e.ForwardBasis = "TRAILING_ONLY"
	if err := e.Validate(); err != nil {
		t.Errorf("TRAILING_ONLY must validate: %v", err)
	}
}

func TestWithCoverAddsTheCountsAndTheShare(t *testing.T) {
	d1 := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	d2 := d1.AddDate(0, 0, 1)
	d3 := d1.AddDate(0, 0, 2)
	rows := []report.PerformanceRow{{Day: d1, PlansConfirmed: 2, ReceivedByItem: []report.ReceivedItem{}}, {Day: d3, ReceivedByItem: []report.ReceivedItem{}}}
	got := report.WithCover(rows, []report.DayCover{{Day: d1, Assessed: 3, Low: 1}, {Day: d2, Assessed: 4, Low: 3}})
	if len(got) != 3 {
		t.Fatalf("rows = %d, want 3 (a day only the cover knows appears)", len(got))
	}
	if got[0].PlansConfirmed != 2 || got[0].AssessedItems != 3 || got[0].LowCoverItems != 1 || got[0].LowCoverShare == nil || *got[0].LowCoverShare != 0.3333 {
		t.Fatalf("day 1 = %+v", got[0])
	}
	if !got[1].Day.Equal(d2) || got[1].AssessedItems != 4 || *got[1].LowCoverShare != 0.75 || got[1].ReceivedByItem == nil {
		t.Fatalf("day 2 = %+v", got[1])
	}
	if got[2].AssessedItems != 0 || got[2].LowCoverShare != nil {
		t.Fatalf("a day without cover has no share: %+v", got[2])
	}
}

func TestWithCoverOfNothingKeepsTheRows(t *testing.T) {
	got := report.WithCover(nil, nil)
	if got == nil || len(got) != 0 {
		t.Fatalf("got %v, want empty non-nil", got)
	}
	d := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	got = report.WithCover([]report.PerformanceRow{{Day: d}}, nil)
	if len(got) != 1 || got[0].LowCoverShare != nil || got[0].AssessedItems != 0 {
		t.Fatalf("got %+v", got)
	}
}
