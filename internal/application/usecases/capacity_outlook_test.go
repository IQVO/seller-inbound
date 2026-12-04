package usecases_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/application/views"
)

func reserve(t *testing.T, e *env, month, node string, dm3 int64) {
	t.Helper()
	if err := e.store.Capacity().Reserve(context.Background(), "S-1", month, node, dm3, t0); err != nil {
		t.Fatal(err)
	}
}

func nodeOf(t *testing.T, m views.OutlookMonth, id string) views.OutlookNode {
	t.Helper()
	for _, n := range m.Nodes {
		if n.NodeID == id {
			return n
		}
	}
	t.Fatalf("month %s has no node %s: %+v", m.Month, id, m.Nodes)
	return views.OutlookNode{}
}

func i64(n int64) *int64 { return &n }

func seedOutlook(t *testing.T, e *env) {
	t.Helper()
	volumeNode(t, e, "n-a", "FULFILLMENT_CENTER", "reg-1", 1000)
	volumeNode(t, e, "n-b", "FULFILLMENT_CENTER", "reg-1", 0) // declares no limit
	volumeNode(t, e, "n-c", "FULFILLMENT_CENTER", "reg-1", 500)
	reserve(t, e, "2026-10", "n-a", 300)
	reserve(t, e, "2026-09", "n-a", 100)
	// 2026-08 has no row for n-a: a gap month is not a zero
	reserve(t, e, "2026-07", "n-a", 200)
	reserve(t, e, "2026-09", "n-b", 50)
	reserve(t, e, "2026-07", "n-c", 400) // older than the previous month: not a node of the outlook
}

// t0 is 2026-10-24: the current month is 2026-10.
func TestOutlookListsTheNodesOfTheCurrentAndThePreviousMonth(t *testing.T) {
	e := newEnv(t)
	seedOutlook(t, e)
	out, err := e.svc.GetSellerCapacityOutlook(context.Background(), "S-1")
	if err != nil || len(out.Months) != 3 {
		t.Fatalf("out = %+v err = %v", out, err)
	}
	for i, want := range []struct{ month, kind string }{{"2026-10", "CURRENT"}, {"2026-11", "ESTIMATE"}, {"2026-12", "ESTIMATE"}} {
		if out.Months[i].Month != want.month || out.Months[i].Kind != want.kind || len(out.Months[i].Nodes) != 2 {
			t.Fatalf("month %d = %+v, want %v with two nodes (n-a, n-b)", i, out.Months[i], want)
		}
	}
}

func TestOutlookCarriesTheDeclaredFigureFlatAndTheHistoryMean(t *testing.T) {
	e := newEnv(t)
	seedOutlook(t, e)
	out, err := e.svc.GetSellerCapacityOutlook(context.Background(), "S-1")
	if err != nil {
		t.Fatal(err)
	}
	cur := views.OutlookNode{NodeID: "n-a", LimitDm3: i64(1000), ReservedDm3: 300, ExpectedDm3: i64(150), HeadroomDm3: i64(850), Basis: "DECLARED_FLAT"}
	if got := nodeOf(t, out.Months[0], "n-a"); !reflect.DeepEqual(got, cur) {
		t.Fatalf("current n-a = %+v, want %+v", got, cur)
	}
	est := cur
	est.ReservedDm3 = 0
	if got := nodeOf(t, out.Months[2], "n-a"); !reflect.DeepEqual(got, est) {
		t.Fatalf("estimate n-a = %+v, want %+v", got, est)
	}
}

func TestOutlookOfANodeWithoutADeclaredLimitHasNoLimitAndNoHeadroom(t *testing.T) {
	e := newEnv(t)
	seedOutlook(t, e)
	out, _ := e.svc.GetSellerCapacityOutlook(context.Background(), "S-1")
	want := views.OutlookNode{NodeID: "n-b", ExpectedDm3: i64(50), Basis: "DECLARED_FLAT"}
	if got := nodeOf(t, out.Months[1], "n-b"); !reflect.DeepEqual(got, want) {
		t.Fatalf("n-b = %+v, want %+v", got, want)
	}
}

func TestOutlookWithoutHistoryOmitsTheExpectedFigure(t *testing.T) {
	e := newEnv(t)
	volumeNode(t, e, "n-a", "FULFILLMENT_CENTER", "reg-1", 1000)
	reserve(t, e, "2026-10", "n-a", 300)
	out, err := e.svc.GetSellerCapacityOutlook(context.Background(), "S-1")
	if err != nil {
		t.Fatal(err)
	}
	n := nodeOf(t, out.Months[1], "n-a")
	if n.ExpectedDm3 != nil || n.HeadroomDm3 != nil || *n.LimitDm3 != 1000 {
		t.Fatalf("no history: %+v", n)
	}
}

func TestOutlookOfASellerWithNoReservationHasThreeEmptyMonths(t *testing.T) {
	e := newEnv(t)
	volumeNode(t, e, "n-a", "FULFILLMENT_CENTER", "reg-1", 1000)
	out, err := e.svc.GetSellerCapacityOutlook(context.Background(), "S-1")
	if err != nil || len(out.Months) != 3 || out.Months[0].Nodes == nil || len(out.Months[0].Nodes) != 0 {
		t.Fatalf("out = %+v err = %v, want three months with empty non-nil node lists", out, err)
	}
}

func TestOutlookOfAnUnknownSellerIsNotFound(t *testing.T) {
	e := newEnv(t)
	if _, err := e.svc.GetSellerCapacityOutlook(context.Background(), "S-404"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("err = %v, want not found", err)
	}
}

func TestOutlookCrossesTheYear(t *testing.T) {
	e := newEnv(t)
	volumeNode(t, e, "n-a", "FULFILLMENT_CENTER", "reg-1", 1000)
	e.clock.Set(time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC))
	reserve(t, e, "2026-12", "n-a", 10)
	out, err := e.svc.GetSellerCapacityOutlook(context.Background(), "S-1")
	if err != nil || out.Months[1].Month != "2027-01" || out.Months[2].Month != "2027-02" {
		t.Fatalf("out = %+v err = %v", out, err)
	}
}
