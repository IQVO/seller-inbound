package fastassortment_test

import (
	"testing"

	fa "github.com/claudioed/seller-inbound/internal/domain/fastassortment"
)

func TestMeasureHitRateAndCompletedOrderShare(t *testing.T) {
	plan := []string{"a", "b"}
	lines := []fa.OrderLine{
		line("o1", "a", "fast", "r1", 4), line("o1", "b", "fast", "r1", 1), // whole in plan, whole at node
		line("o2", "a", "fast", "r1", 2), line("o2", "b", "other", "r1", 3), // whole in plan, split
		line("o3", "a", "other", "r1", 10), line("o3", "z", "other", "r1", 1), // not whole in plan
		line("o4", "b", "elsewhere", "r2", 100), line("o4", "z", "n9", "r1", 1), // advised item in another region: not counted, order not whole
	}
	got := fa.Measure(plan, lines, "fast", "r1")
	want := fa.Coverage{AdvisedUnitsAtNode: 7, AdvisedUnitsInRegion: 20, OrdersWholeInPlan: 2, OrdersWholeInPlanAtNode: 1}
	if got != want {
		t.Fatalf("coverage = %+v, want %+v", got, want)
	}
	if r, ok := got.HitRate(); !ok || r != 0.35 {
		t.Errorf("hit rate = %v %v, want 0.35", r, ok)
	}
	if r, ok := got.CompletedOrderShare(); !ok || r != 0.5 {
		t.Errorf("completed order share = %v %v, want 0.5", r, ok)
	}
}

func TestMeasureWithNothingToMeasureOmitsTheRates(t *testing.T) {
	got := fa.Measure([]string{"a"}, nil, "fast", "r1")
	if _, ok := got.HitRate(); ok {
		t.Error("hit rate must be omitted when the region sold none of the advised items")
	}
	if _, ok := got.CompletedOrderShare(); ok {
		t.Error("completed order share must be omitted when no order is whole in the plan")
	}
}
