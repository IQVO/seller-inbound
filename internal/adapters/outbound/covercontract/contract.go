// Package covercontract is THE contract of the SellerCover port (ADR 0021):
// the owner-scoped stock, the seller's demand, the forecast sums and the stored
// cover state. One suite, run against the in-memory double
// (memory/cover_contract_test.go) and against real Postgres
// (postgres/cover_integration_test.go), so the double cannot drift.
package covercontract

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/domain/cover"
	"github.com/claudioed/seller-inbound/internal/domain/forecast"
	"github.com/claudioed/seller-inbound/internal/domain/network"
)

// Env is one EMPTY store behind the ports the suite drives.
type Env struct {
	Cover     ports.SellerCover
	Demand    ports.DemandHeatView
	Forecasts ports.ForecastStore
}

const (
	sellerA = "sel-a"
	sellerB = "sel-b"
	item1   = "itm-1"
	item2   = "itm-2"
)

var (
	ctx = context.Background()
	t0  = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
)

// Run runs every case against a fresh Env from newEnv.
func Run(t *testing.T, newEnv func(t *testing.T) Env) {
	t.Run("stock sums over nodes, keeps the newest asOf and is per seller", func(t *testing.T) { stock(t, newEnv(t)) })
	t.Run("seller demand counts owned lines in the window; released units count every owner", func(t *testing.T) { demand(t, newEnv(t)) })
	t.Run("a re-release replaces the owner and a cancel removes the lines", func(t *testing.T) { reRelease(t, newEnv(t)) })
	t.Run("forecasted units sum the regions of the weeks in range for one method", func(t *testing.T) { forecasted(t, newEnv(t)) })
	t.Run("state round-trips, counts and reports the last assessment", func(t *testing.T) { states(t, newEnv(t)) })
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func stock(t *testing.T, e Env) {
	save := func(seller, item, node string, qty int, at time.Time) {
		must(t, e.Cover.SaveStock(ctx, cover.StockRow{SellerID: seller, CatalogItemID: item, NodeID: node, AvailableQty: qty, AsOf: at}))
	}
	if got, err := e.Cover.StockUnits(ctx, sellerA, item1); err != nil || got != 0 {
		t.Fatalf("empty store: %d %v, want 0", got, err)
	}
	save(sellerA, item1, "fc-1", 10, t0)
	save(sellerA, item1, "fc-2", 5, t0)
	save(sellerB, item1, "fc-1", 99, t0)
	save(sellerA, item2, "fc-1", 7, t0)
	if got, _ := e.Cover.StockUnits(ctx, sellerA, item1); got != 15 {
		t.Fatalf("seller A item 1 = %d, want 15 (two nodes, the other owner apart)", got)
	}
	save(sellerA, item1, "fc-1", 99, t0.Add(-time.Hour)) // older: ignored
	if got, _ := e.Cover.StockUnits(ctx, sellerA, item1); got != 15 {
		t.Fatalf("an older asOf changed the stock: %d", got)
	}
	save(sellerA, item1, "fc-1", 0, t0.Add(time.Hour)) // newer: replaces, a zero counts
	if got, _ := e.Cover.StockUnits(ctx, sellerA, item1); got != 5 {
		t.Fatalf("after a newer zero = %d, want 5", got)
	}
}

func release(t *testing.T, e Env, asg string, at time.Time, lines ...network.ReleaseLine) {
	t.Helper()
	must(t, e.Demand.RecordDemand(ctx, network.DemandRelease{AssignmentID: asg, GroupNo: 1, NodeID: "fc-1", ReleasedAt: at, Lines: lines}))
}

func demand(t *testing.T, e Env) {
	from, to := t0.AddDate(0, 0, -28), t0
	release(t, e, "as-1", t0.AddDate(0, 0, -3), network.ReleaseLine{LineNo: 1, CatalogItemID: item1, Quantity: 4, OwnerRef: sellerA},
		network.ReleaseLine{LineNo: 2, CatalogItemID: item2, Quantity: 1}) // operator-owned
	release(t, e, "as-2", t0.AddDate(0, 0, -10), network.ReleaseLine{LineNo: 1, CatalogItemID: item1, Quantity: 6, OwnerRef: sellerA})
	release(t, e, "as-3", t0.AddDate(0, 0, -5), network.ReleaseLine{LineNo: 1, CatalogItemID: item1, Quantity: 2, OwnerRef: sellerB})
	release(t, e, "as-4", t0.AddDate(0, 0, -29), network.ReleaseLine{LineNo: 1, CatalogItemID: item1, Quantity: 50, OwnerRef: sellerA}) // before the window
	release(t, e, "as-5", t0, network.ReleaseLine{LineNo: 1, CatalogItemID: item1, Quantity: 70, OwnerRef: sellerA})                    // at the exclusive end
	got, err := e.Cover.SellerDemand(ctx, from, to)
	must(t, err)
	want := []cover.SellerDemand{{SellerID: sellerA, CatalogItemID: item1, Units: 10}, {SellerID: sellerB, CatalogItemID: item1, Units: 2}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("seller demand = %+v, want %+v", got, want)
	}
	units, err := e.Cover.ReleasedUnits(ctx, from, to)
	must(t, err)
	if !reflect.DeepEqual(units, map[string]int64{item1: 12, item2: 1}) {
		t.Fatalf("released units = %v, want item1 12 (every owner) and item2 1", units)
	}
}

func reRelease(t *testing.T, e Env) {
	from, to := t0.AddDate(0, 0, -28), t0.Add(time.Hour)
	release(t, e, "as-1", t0.AddDate(0, 0, -1), network.ReleaseLine{LineNo: 1, CatalogItemID: item1, Quantity: 4, OwnerRef: sellerA})
	release(t, e, "as-1", t0.AddDate(0, 0, -1), network.ReleaseLine{LineNo: 1, CatalogItemID: item1, Quantity: 4, OwnerRef: sellerB})
	got, _ := e.Cover.SellerDemand(ctx, from, to)
	if !reflect.DeepEqual(got, []cover.SellerDemand{{SellerID: sellerB, CatalogItemID: item1, Units: 4}}) {
		t.Fatalf("after the re-release = %+v, want seller B only", got)
	}
	must(t, e.Demand.CancelDemand(ctx, "as-1", 1))
	if got, _ = e.Cover.SellerDemand(ctx, from, to); len(got) != 0 {
		t.Fatalf("after the cancel = %+v, want none", got)
	}
	if units, _ := e.Cover.ReleasedUnits(ctx, from, to); len(units) != 0 {
		t.Fatalf("released units after the cancel = %v, want none", units)
	}
}

func forecasted(t *testing.T, e Env) {
	mon := forecast.WeekStart(t0)
	row := func(method, item, region string, week time.Time, units int) forecast.StoredRow {
		return forecast.StoredRow{Method: method, CatalogItemID: item, RegionID: region, WeekStart: week, ForecastUnits: units, ComputedAt: t0}
	}
	_, err := e.Forecasts.SaveForecasts(ctx, []forecast.StoredRow{
		row(forecast.Method, item1, "reg-e", mon.AddDate(0, 0, 7), 10),
		row(forecast.Method, item1, "reg-w", mon.AddDate(0, 0, 7), 5),
		row(forecast.Method, item1, "reg-e", mon.AddDate(0, 0, 21), 20),
		row(forecast.Method, item1, "reg-e", mon.AddDate(0, 0, 28), 1000), // the exclusive end week
		row(forecast.Method, item2, "reg-e", mon.AddDate(0, 0, 14), 3),
		row("other-method", item1, "reg-e", mon.AddDate(0, 0, 7), 777),
	}, mon)
	must(t, err)
	got, err := e.Cover.ForecastedUnits(ctx, forecast.Method, mon, mon.AddDate(0, 0, 28))
	must(t, err)
	if !reflect.DeepEqual(got, map[string]int64{item1: 35, item2: 3}) {
		t.Fatalf("forecasted units = %v, want item1 35 and item2 3", got)
	}
}

func states(t *testing.T, e Env) {
	if _, ok, err := e.Cover.State(ctx, sellerA, item1); err != nil || ok {
		t.Fatalf("empty store has a state: %v %v", ok, err)
	}
	if _, ok, err := e.Cover.LastAssessedAt(ctx); err != nil || ok {
		t.Fatalf("empty store has an assessment: %v %v", ok, err)
	}
	s := cover.State{SellerID: sellerA, CatalogItemID: item1, Low: true, CoverBackDays: 12.5, CoverFwdDays: 9.33, ForwardBasis: cover.BasisForecast, AssessedAt: t0}
	must(t, e.Cover.SaveState(ctx, s))
	must(t, e.Cover.SaveState(ctx, cover.State{SellerID: sellerA, CatalogItemID: item2, Low: false, CoverBackDays: 60, CoverFwdDays: 60, ForwardBasis: cover.BasisTrailing, AssessedAt: t0.Add(time.Minute)}))
	must(t, e.Cover.SaveState(ctx, cover.State{SellerID: sellerB, CatalogItemID: item1, Low: true, ForwardBasis: cover.BasisTrailing, AssessedAt: t0}))
	got, ok, err := e.Cover.State(ctx, sellerA, item1)
	if err != nil || !ok || !reflect.DeepEqual(got, s) {
		t.Fatalf("state = %+v %v %v, want %+v", got, ok, err, s)
	}
	counts(t, e, sellerA, 2, 1)
	counts(t, e, "sel-nobody", 0, 0)
	s.Low, s.AssessedAt = false, t0.Add(24*time.Hour)
	must(t, e.Cover.SaveState(ctx, s)) // overwrites
	counts(t, e, sellerA, 2, 0)
	if at, ok, err := e.Cover.LastAssessedAt(ctx); err != nil || !ok || !at.Equal(t0.Add(24*time.Hour)) {
		t.Fatalf("last assessed = %v %v %v, want %v", at, ok, err, t0.Add(24*time.Hour))
	}
}

func counts(t *testing.T, e Env, seller string, wantAssessed, wantLow int) {
	t.Helper()
	if a, l, err := e.Cover.Counts(ctx, seller); err != nil || a != wantAssessed || l != wantLow {
		t.Fatalf("counts of %s = %d assessed %d low %v, want %d and %d", seller, a, l, err, wantAssessed, wantLow)
	}
}
