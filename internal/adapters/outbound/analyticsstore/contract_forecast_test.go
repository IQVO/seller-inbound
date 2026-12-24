package analyticsstore_test

import (
	"errors"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/analytics/report"
)

// The forecast contracts of ADR 0019. Mondays: nov2 (a Monday) and nov9.
var (
	week1 = nov2
	week2 = nov2.AddDate(0, 0, 7)
	week3 = nov2.AddDate(0, 0, 14)
	weeks = report.Range{From: week1, To: week3} // the Mondays nov2 and nov9
)

func (d *seeder) score(region string, week time.Time, forecast, actual, absErr, items int) {
	d.apply(report.Event{Kind: report.KindDemandForecastScored, Method: "seasonal-calendar-v1", RegionID: region, WeekStart: week,
		ForecastUnits: forecast, ActualUnits: actual, AbsErrorUnits: absErr, ItemCount: items, OccurredAt: week.AddDate(0, 0, 8)})
}

func (d *seeder) advisoryNodes(seller, item string, at time.Time, nodes ...string) {
	var ns []report.AdvisoryNode
	for _, n := range nodes {
		ns = append(ns, report.AdvisoryNode{NodeID: n, RegionID: "reg-east", SuggestedUnits: 5})
	}
	d.apply(report.Event{Kind: report.KindPlacementPlanSuggested, SellerID: seller, CatalogItemID: item, OccurredAt: at, Nodes: ns})
}

func (d *seeder) receiptAt(seller, node string, at time.Time, lines ...report.ReceivedLine) {
	d.apply(report.Event{Kind: report.KindInboundShipmentReceived, SellerID: seller, NodeID: node, OccurredAt: at, Lines: lines})
}

func contractForecastScores(t *testing.T, s store) {
	if got, err := s.ForecastScores(ctx, weeks); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("an empty store: %#v %v, want empty non-nil", got, err)
	}
	d := &seeder{t: t, s: s}
	d.score("reg-west", week1, 5, 3, 2, 1)
	d.score("reg-east", week2, 20, 18, 4, 3)
	d.score("reg-east", week1, 140, 152, 18, 12)
	d.score("reg-east", week3, 1, 1, 0, 1) // the Monday at the exclusive end: out
	got, err := s.ForecastScores(ctx, weeks)
	if err != nil {
		t.Fatal(err)
	}
	want := []report.WeekRegionScore{
		{WeekStart: week1, RegionID: "reg-east", ForecastUnits: 140, ActualUnits: 152, AbsErrorUnits: 18, ItemCount: 12},
		{WeekStart: week1, RegionID: "reg-west", ForecastUnits: 5, ActualUnits: 3, AbsErrorUnits: 2, ItemCount: 1},
		{WeekStart: week2, RegionID: "reg-east", ForecastUnits: 20, ActualUnits: 18, AbsErrorUnits: 4, ItemCount: 3},
	}
	assertDays(t, "scores", got, want, func(c report.WeekRegionScore) time.Time { return c.WeekStart })
}

func contractScoreReplay(t *testing.T, s store) {
	d := &seeder{t: t, s: s}
	d.score("reg-east", week1, 10, 12, 2, 1)
	// The same score published again under another CloudEvents id (the OLTP rows were rebuilt): one fact.
	again := report.Event{Kind: report.KindDemandForecastScored, EventID: "evt-again", SubjectID: "seasonal-calendar-v1:reg-east:2026-11-02", At: week2,
		OccurredAt: week2, Method: "seasonal-calendar-v1", RegionID: "reg-east", WeekStart: week1, ForecastUnits: 10, ActualUnits: 12, AbsErrorUnits: 2, ItemCount: 1}
	if _, err := s.Apply(ctx, again); err != nil {
		t.Fatalf("a repeated score id must not be an error: %v", err)
	}
	got, _ := s.ForecastScores(ctx, weeks)
	if len(got) != 1 {
		t.Fatalf("scores = %+v, want one", got)
	}
	// Another method is not part of the report of ForecastMethod().
	other := again
	other.EventID, other.Method = "evt-other", "other-v1"
	if _, err := s.Apply(ctx, other); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.ForecastScores(ctx, weeks); len(got) != 1 {
		t.Fatalf("scores of another method leaked: %+v", got)
	}
}

func contractPlacementHits(t *testing.T, s store) {
	d := &seeder{t: t, s: s}
	if got, err := s.PlacementWeeks(ctx, weeks); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("an empty store: %#v %v, want empty non-nil", got, err)
	}
	a1 := week1.Add(10 * time.Hour)
	d.advisoryNodes("s1", "item-1", a1, "fc-a", "fc-b")              // hit: R1 at fc-b
	d.advisoryNodes("s1", "item-2", a1.Add(time.Hour), "fc-a")       // miss: received at another node
	d.advisoryNodes("s2", "item-1", week1.Add(24*time.Hour), "fc-a") // miss: received after 28 days
	d.advisoryNodes("s1", "item-3", week1.Add(30*time.Hour))         // no suggestion: not counted
	d.advisoryNodes("s1", "item-1", week2.Add(time.Hour), "fc-a")    // week 2, miss: the only fc-a receipt is BEFORE it
	d.advisoryNodes("s3", "item-4", week2.Add(2*time.Hour), "fc-a")  // week 2, hit exactly 28 days minus a second later
	d.advisoryNodes("s1", "item-1", week3.Add(time.Hour), "fc-a")    // out of the range
	d.receiptAt("s1", "fc-b", week2.Add(24*time.Hour), line("g-1", "item-1", 4))
	d.receiptAt("s1", "fc-z", week2, line("g-2", "item-2", 4))
	d.receiptAt("s2", "fc-a", week1.Add(24*time.Hour).AddDate(0, 0, 28), line("g-1", "item-1", 4))
	d.receiptAt("s1", "fc-a", week1.Add(time.Hour), line("g-1", "item-1", 4)) // before the week-2 advisory
	d.receiptAt("s3", "fc-a", week2.Add(2*time.Hour).AddDate(0, 0, 28).Add(-time.Second), line("g-4", "item-4", 1))
	d.receiptAt("s1", "fc-a", week1.Add(time.Hour), line("g-9", "", 1)) // an unresolved line never matches
	got, err := s.PlacementWeeks(ctx, weeks)
	if err != nil {
		t.Fatal(err)
	}
	want := []report.WeekPlacement{{WeekStart: week1, Advisories: 3, Hits: 1}, {WeekStart: week2, Advisories: 2, Hits: 1}}
	assertDays(t, "placement", got, want, func(c report.WeekPlacement) time.Time { return c.WeekStart })
}

func contractForecastRejected(t *testing.T, s store) {
	e := report.Event{Kind: report.KindDemandForecastScored, EventID: "evt-bad", SubjectID: "x", At: week2, OccurredAt: week2,
		Method: "seasonal-calendar-v1", RegionID: "", WeekStart: week1}
	if applied, err := s.Apply(ctx, e); applied || !errors.Is(err, report.ErrRejected) {
		t.Fatalf("a score without a region: applied=%v err=%v, want ErrRejected", applied, err)
	}
	if got, _ := s.ForecastScores(ctx, weeks); len(got) != 0 {
		t.Fatalf("a rejected score left a row: %+v", got)
	}
}
