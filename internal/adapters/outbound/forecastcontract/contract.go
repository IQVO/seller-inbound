// Package forecastcontract is THE contract of the forecast ports (ADR 0019):
// DemandCalendar and ForecastStore. One suite, run against the in-memory
// doubles (memory/forecast_contract_test.go) and against real Postgres
// (postgres/forecast_integration_test.go), so the doubles cannot drift.
package forecastcontract

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/domain/demandcalendar"
	"github.com/claudioed/seller-inbound/internal/domain/forecast"
	"github.com/claudioed/seller-inbound/internal/domain/network"
)

// Env is one EMPTY store behind the ports the suite drives.
type Env struct {
	Calendar ports.DemandCalendar
	Forecast ports.ForecastStore
	Nodes    ports.NodeViewRepository
	Demand   ports.DemandHeatView
}

const (
	idA   = "dce-a"
	idB   = "dce-b"
	idC   = "dce-c"
	east  = "reg-east"
	item1 = "itm-1"
)

var (
	ctx = context.Background()
	w0  = time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC) // a Monday
)

func week(n int) time.Time { return w0.AddDate(0, 0, 7*n) }

// Run runs every case against a fresh Env from newEnv.
func Run(t *testing.T, newEnv func(t *testing.T) Env) {
	t.Run("calendar round-trips, retires and refuses a stale save", func(t *testing.T) { calendarLifecycle(t, newEnv(t)) })
	t.Run("calendar list filters by region and state", func(t *testing.T) { calendarList(t, newEnv(t)) })
	t.Run("weekly demand sums per item, region and ISO week", func(t *testing.T) { weeklyDemand(t, newEnv(t)) })
	t.Run("a refresh never rewrites a frozen week", func(t *testing.T) { frozenRows(t, newEnv(t)) })
	t.Run("forecast reads filter and order", func(t *testing.T) { forecastReads(t, newEnv(t)) })
	t.Run("scoring twice yields one row", func(t *testing.T) { scoresOnce(t, newEnv(t)) })
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func entry(t *testing.T, id, region string, start time.Time) *demandcalendar.Entry {
	t.Helper()
	e, err := demandcalendar.Create(demandcalendar.NewEntry{ID: demandcalendar.ID(id), Kind: demandcalendar.DealEvent,
		RegionID: region, StartDate: start, EndDate: start.AddDate(0, 0, 2), LiftBps: 30000}, w0.Add(9*time.Hour))
	must(t, err)
	return e
}

func calendarLifecycle(t *testing.T, env Env) {
	e := entry(t, "dce-1", east, week(1))
	must(t, env.Calendar.Save(ctx, e))
	got, err := env.Calendar.Get(ctx, "dce-1")
	must(t, err)
	if got.Snapshot() != e.Snapshot() {
		t.Fatalf("round trip: %+v != %+v", got.Snapshot(), e.Snapshot())
	}
	if _, err := env.Calendar.Get(ctx, "dce-x"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("miss: %v, want ErrNotFound", err)
	}
	if err := env.Calendar.Save(ctx, entry(t, "dce-1", east, week(1))); !errors.Is(err, ports.ErrConcurrentUpdate) {
		t.Fatalf("a second create of the same id: %v, want ErrConcurrentUpdate", err)
	}
	stale, _ := env.Calendar.Get(ctx, "dce-1")
	must(t, got.Retire(w0.Add(10*time.Hour)))
	must(t, env.Calendar.Save(ctx, got))
	if err := stale.Retire(w0.Add(11 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := env.Calendar.Save(ctx, stale); !errors.Is(err, ports.ErrConcurrentUpdate) {
		t.Fatalf("a stale save: %v, want ErrConcurrentUpdate", err)
	}
	again, _ := env.Calendar.Get(ctx, "dce-1")
	if s := again.Snapshot(); s.State != demandcalendar.Retired || s.Revision != 2 || s.RetiredAt.IsZero() {
		t.Fatalf("retired entry = %+v", s)
	}
}

func calendarList(t *testing.T, env Env) {
	retired := entry(t, idC, east, week(2))
	must(t, env.Calendar.Save(ctx, retired))
	must(t, retired.Retire(w0.Add(time.Hour)))
	must(t, env.Calendar.Save(ctx, retired))
	for _, e := range []*demandcalendar.Entry{
		entry(t, idB, east, week(1)), entry(t, idA, "", week(1)), entry(t, "dce-d", "reg-west", week(0)),
	} {
		must(t, env.Calendar.Save(ctx, e))
	}
	ids := func(region string, state demandcalendar.State) []string {
		list, err := env.Calendar.List(ctx, region, state)
		must(t, err)
		out := []string{}
		for _, e := range list {
			out = append(out, string(e.Snapshot().ID))
		}
		return out
	}
	eq := func(got, want []string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("got %v, want %v", got, want)
			}
		}
	}
	eq(ids("", ""), []string{"dce-d", idA, idB, idC})                  // start date, then id
	eq(ids(east, ""), []string{idA, idB, idC})                         // its own and the global ones
	eq(ids(east, demandcalendar.Active), []string{idA, idB})           //
	eq(ids("", demandcalendar.Retired), []string{idC})                 //
	eq(ids("reg-none", demandcalendar.Active), []string{idA})          // only the global entry
	eq(ids("reg-west", demandcalendar.Active), []string{"dce-d", idA}) //
}

func node(t *testing.T, env Env, id, region string) {
	t.Helper()
	n, err := network.Node{}.Registered(id, network.TypeFulfillmentCenter, network.OperatorVendor, region)
	must(t, err)
	must(t, env.Nodes.Save(ctx, n.Activated(id)))
}

func release(t *testing.T, env Env, assignment, node, item string, qty int, at time.Time) {
	t.Helper()
	must(t, env.Demand.RecordDemand(ctx, network.DemandRelease{AssignmentID: assignment, GroupNo: 1, NodeID: node, ReleasedAt: at,
		Lines: []network.ReleaseLine{{LineNo: 1, CatalogItemID: item, Quantity: qty}}}))
}

func weeklyDemand(t *testing.T, env Env) {
	node(t, env, "fc-a", east)
	node(t, env, "fc-b", east)
	node(t, env, "fc-w", "reg-west")
	sat, sun, mon := week(0).AddDate(0, 0, -2).Add(23*time.Hour), week(0).Add(-time.Second), week(0)
	release(t, env, "as-1", "fc-a", item1, 5, sat)     // week -1
	release(t, env, "as-2", "fc-b", item1, 7, sun)     // week -1, same region other node
	release(t, env, "as-3", "fc-a", item1, 3, mon)     // week 0 (Monday 00:00 starts it)
	release(t, env, "as-4", "fc-w", item1, 4, sat)     // other region
	release(t, env, "as-5", "fc-a", "itm-2", 9, sat)   // other item
	release(t, env, "as-6", "fc-nope", item1, 99, sat) // a node the view has not seen: no region, no demand
	got, err := env.Forecast.WeeklyDemand(ctx, week(-1), week(1))
	must(t, err)
	want := []forecast.WeeklyDemand{
		{CatalogItemID: item1, RegionID: east, WeekStart: week(-1), Units: 12},
		{CatalogItemID: item1, RegionID: east, WeekStart: week(0), Units: 3},
		{CatalogItemID: "itm-2", RegionID: east, WeekStart: week(-1), Units: 9},
		{CatalogItemID: item1, RegionID: "reg-west", WeekStart: week(-1), Units: 4},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("row %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	bounded, err := env.Forecast.WeeklyDemand(ctx, week(0), week(1))
	must(t, err)
	if len(bounded) != 1 || bounded[0].Units != 3 {
		t.Fatalf("[from, to) must exclude the earlier week: %+v", bounded)
	}
}

func row(item, region string, w time.Time, units int, at time.Time) forecast.StoredRow {
	return forecast.StoredRow{Method: forecast.Method, CatalogItemID: item, RegionID: region, WeekStart: w,
		ForecastUnits: units, CalendarRevision: 3, ComputedAt: at}
}

func frozenRows(t *testing.T, env Env) {
	first := w0.Add(2 * time.Hour)
	n, err := env.Forecast.SaveForecasts(ctx, []forecast.StoredRow{
		row(item1, east, week(1), 10, first), row(item1, east, week(2), 10, first), row(item1, east, week(3), 10, first),
	}, week(0))
	must(t, err)
	if n != 3 {
		t.Fatalf("wrote %d rows, want 3", n)
	}
	// A week later: the current week is week(1). Its row is frozen; week 2 and 3 move; week 1 of a NEW item is not created.
	later := first.Add(7 * 24 * time.Hour)
	n, err = env.Forecast.SaveForecasts(ctx, []forecast.StoredRow{
		row(item1, east, week(1), 99, later), row(item1, east, week(2), 20, later), row(item1, east, week(3), 30, later),
		row("itm-9", east, week(1), 5, later),
	}, week(1))
	must(t, err)
	if n != 2 {
		t.Fatalf("wrote %d rows, want 2 (weeks 2 and 3)", n)
	}
	got, err := env.Forecast.Forecasts(ctx, forecast.Method, "", "", week(0), week(5))
	must(t, err)
	units := map[string]int{}
	for _, r := range got {
		units[r.CatalogItemID+r.WeekStart.Format("-01-02")] = r.ForecastUnits
	}
	if len(got) != 3 || units[item1+week(1).Format("-01-02")] != 10 || units[item1+week(2).Format("-01-02")] != 20 ||
		units[item1+week(3).Format("-01-02")] != 30 {
		t.Fatalf("rows = %+v", got)
	}
	if got[0].CalendarRevision != 3 || !got[0].ComputedAt.Equal(first) {
		t.Fatalf("the frozen row keeps its computed_at: %+v", got[0])
	}
}

func forecastReads(t *testing.T, env Env) {
	at := w0.Add(time.Hour)
	_, err := env.Forecast.SaveForecasts(ctx, []forecast.StoredRow{
		row("itm-2", "reg-west", week(2), 4, at), row(item1, "reg-west", week(1), 3, at),
		row(item1, east, week(2), 2, at), row(item1, east, week(1), 1, at),
		{Method: "other-v1", CatalogItemID: item1, RegionID: east, WeekStart: week(1), ForecastUnits: 50, ComputedAt: at},
	}, week(0))
	must(t, err)
	all, err := env.Forecast.Forecasts(ctx, forecast.Method, "", "", week(1), week(3))
	must(t, err)
	order := ""
	for _, r := range all {
		order += r.RegionID + "/" + r.CatalogItemID + "/" + r.WeekStart.Format("01-02") + " "
	}
	if order != "reg-east/itm-1/12-14 reg-east/itm-1/12-21 reg-west/itm-1/12-14 reg-west/itm-2/12-21 " {
		t.Fatalf("order = %q", order)
	}
	one, _ := env.Forecast.Forecasts(ctx, forecast.Method, item1, east, week(2), week(3))
	if len(one) != 1 || one[0].ForecastUnits != 2 {
		t.Fatalf("filtered = %+v", one)
	}
	weeks, err := env.Forecast.ForecastWeeks(ctx, forecast.Method, week(0), week(2))
	must(t, err)
	if len(weeks) != 1 || !weeks[0].Equal(week(1)) {
		t.Fatalf("weeks = %v", weeks)
	}
	last, ok, err := env.Forecast.LastComputedAt(ctx, forecast.Method)
	must(t, err)
	if !ok || !last.Equal(at) {
		t.Fatalf("last = %v %v", last, ok)
	}
	if _, ok, _ := env.Forecast.LastComputedAt(ctx, "none-v1"); ok {
		t.Fatal("a method with no rows has no last computed_at")
	}
}

func scoresOnce(t *testing.T, env Env) {
	s := forecast.ScoreRow{Method: forecast.Method, RegionID: east, WeekStart: week(1), ForecastUnits: 10, ActualUnits: 12,
		AbsErrorUnits: 2, ItemCount: 1, ScoredAt: week(2)}
	inserted, err := env.Forecast.SaveScore(ctx, s)
	must(t, err)
	if !inserted {
		t.Fatal("first score must insert")
	}
	s.ActualUnits = 99
	inserted, err = env.Forecast.SaveScore(ctx, s)
	must(t, err)
	if inserted {
		t.Fatal("second score of the same (method, region, week) must not insert")
	}
	_, _ = env.Forecast.SaveScore(ctx, forecast.ScoreRow{Method: forecast.Method, RegionID: "reg-a", WeekStart: week(1), ScoredAt: week(2)})
	got, err := env.Forecast.Scores(ctx, forecast.Method, week(0), week(3))
	must(t, err)
	if len(got) != 2 || got[0].RegionID != "reg-a" || got[1].ActualUnits != 12 || got[1].ScoreID() != "seasonal-calendar-v1:reg-east:2026-12-14" {
		t.Fatalf("scores = %+v", got)
	}
}
