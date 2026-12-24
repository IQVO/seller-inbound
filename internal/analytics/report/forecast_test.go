package report_test

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/analytics/report"
)

var mon = time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)

func scored() report.Event {
	return report.Event{Kind: report.KindDemandForecastScored, EventID: "ev-9", At: mon.Add(2 * time.Hour), SubjectID: "seasonal-calendar-v1:reg-east:2026-12-14",
		OccurredAt: mon.Add(2 * time.Hour), Method: "seasonal-calendar-v1", RegionID: "reg-east", WeekStart: mon,
		ForecastUnits: 10, ActualUnits: 12, AbsErrorUnits: 2, ItemCount: 1}
}

func TestAScoredForecastNeedsNoSellerButNeedsItsOwnFields(t *testing.T) {
	if err := scored().Validate(); err != nil {
		t.Fatalf("Validate = %v, want nil (a score has no seller)", err)
	}
	for name, mutate := range map[string]func(*report.Event){
		"method":       func(e *report.Event) { e.Method = "" },
		"region":       func(e *report.Event) { e.RegionID = "" },
		"week":         func(e *report.Event) { e.WeekStart = time.Time{} },
		"not monday":   func(e *report.Event) { e.WeekStart = mon.AddDate(0, 0, 1) },
		"negative":     func(e *report.Event) { e.ActualUnits = -1 },
		"neg error":    func(e *report.Event) { e.AbsErrorUnits = -1 },
		"neg forecast": func(e *report.Event) { e.ForecastUnits = -1 },
		"neg items":    func(e *report.Event) { e.ItemCount = -1 },
	} {
		e := scored()
		mutate(&e)
		if err := e.Validate(); !errors.Is(err, report.ErrInvalidEvent) {
			t.Errorf("%s: Validate = %v, want ErrInvalidEvent", name, err)
		}
	}
}

func TestScoreIDIsTheDeterministicSubject(t *testing.T) {
	if got := scored().ScoreID(); got != "seasonal-calendar-v1:reg-east:2026-12-14" {
		t.Fatalf("ScoreID = %q", got)
	}
}

func f(v float64) *float64 { return &v }

func TestAccuracyRowsComputeWAPEAndKeepTheOrder(t *testing.T) {
	got := report.AccuracyRows([]report.WeekRegionScore{
		{WeekStart: mon, RegionID: "reg-east", ForecastUnits: 140, ActualUnits: 152, AbsErrorUnits: 18, ItemCount: 12},
		{WeekStart: mon, RegionID: "reg-west", ForecastUnits: 5, ActualUnits: 0, AbsErrorUnits: 5, ItemCount: 1},
	})
	want := []report.AccuracyRow{
		{WeekStart: mon, RegionID: "reg-east", ForecastUnits: 140, ActualUnits: 152, WAPE: f(18.0 / 152.0), Items: 12},
		{WeekStart: mon, RegionID: "reg-west", ForecastUnits: 5, ActualUnits: 0, WAPE: nil, Items: 1},
	}
	if len(got) != 2 {
		t.Fatalf("rows = %+v", got)
	}
	for i := range want {
		g, w := got[i], want[i]
		if !g.WeekStart.Equal(w.WeekStart) || g.RegionID != w.RegionID || g.ForecastUnits != w.ForecastUnits || g.ActualUnits != w.ActualUnits || g.Items != w.Items {
			t.Errorf("row %d = %+v, want %+v", i, g, w)
		}
		if (g.WAPE == nil) != (w.WAPE == nil) || (w.WAPE != nil && math.Abs(*g.WAPE-*w.WAPE) > 1e-12) {
			t.Errorf("row %d WAPE = %v, want %v", i, g.WAPE, w.WAPE)
		}
	}
	if rows := report.AccuracyRows(nil); rows == nil || len(rows) != 0 {
		t.Fatalf("nil input must give an empty, non-nil slice, got %#v", rows)
	}
}

func TestPlacementRowsComputeTheHitRate(t *testing.T) {
	got := report.PlacementRows([]report.WeekPlacement{{WeekStart: mon, Advisories: 4, Hits: 3}, {WeekStart: mon.AddDate(0, 0, 7), Advisories: 0, Hits: 0}})
	if len(got) != 2 || got[0].HitRate == nil || *got[0].HitRate != 0.75 || got[0].Advisories != 4 || got[0].Hits != 3 || got[1].HitRate != nil {
		t.Fatalf("rows = %+v", got)
	}
	if rows := report.PlacementRows(nil); rows == nil || len(rows) != 0 {
		t.Fatalf("nil input must give an empty, non-nil slice, got %#v", rows)
	}
}

func TestTheForecastReportRulesArePinned(t *testing.T) {
	if report.ForecastMethod() != "seasonal-calendar-v1" || report.PlacementHitDays() != 28 {
		t.Fatalf("method %q, hit window %d days", report.ForecastMethod(), report.PlacementHitDays())
	}
}
