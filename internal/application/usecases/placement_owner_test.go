package usecases_test

import (
	"context"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/requests"
)

func ownedAvailability(t *testing.T, e *env, listing, owner string, qty int, at time.Time) {
	t.Helper()
	availabilitySeq++
	err := e.svc.ApplyListingAvailabilityChanged(context.Background(), "ev-own-"+listing+"-"+time.Duration(availabilitySeq).String(),
		requests.ListingAvailabilityChanged{ListingID: listing, CatalogItemID: "item-1", NodeID: "fc-a", AvailableQty: qty, AsOf: at, OwnerRef: owner})
	if err != nil {
		t.Fatal(err)
	}
}

func nodeEvidence(t *testing.T, e *env) map[string]int {
	t.Helper()
	got, err := e.svc.ComputePlacementPlan(context.Background(), requests.ComputePlacementPlan{SellerID: "S-1", CatalogItemID: "item-1", CoverDays: 14})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for _, s := range got.Suggestions {
		out[s.NodeID] = s.NodeAvailabilityUnits
	}
	return out
}

// TestTwoOwnersAtOneNodeBothCountTowardsItsAvailability is the F6 latent
// undercount named by F31's design (evidence 5): listing_availability was keyed
// by (item, node), so the second owner's event overwrote the first one's. The
// worked example declares fc-a 30 (operator) and fc-b 20; a seller's 10 more
// units at fc-a must make it 40, the region 60 and the target 70 - 60 = 10.
func TestTwoOwnersAtOneNodeBothCountTowardsItsAvailability(t *testing.T) {
	e := newEnv(t)
	seedPlacement(t, e)
	ownedAvailability(t, e, "lst-a-sel", "sel-x", 10, t0.Add(-time.Minute))
	got := nodeEvidence(t, e)
	if got["fc-a"] != 40 || got["fc-b"] != 20 {
		t.Fatalf("node availability evidence = %v, want fc-a 40 (30 + 10) and fc-b 20", got)
	}
	plan, _ := e.svc.ComputePlacementPlan(context.Background(), requests.ComputePlacementPlan{SellerID: "S-1", CatalogItemID: "item-1", CoverDays: 14})
	total := 0
	for _, s := range plan.Suggestions {
		total += s.SuggestedUnits
	}
	if total != 10 {
		t.Fatalf("the region target must shrink to 10 once both owners count, got %d: %+v", total, plan.Suggestions)
	}
}

// TestAnOwnersNextEventReplacesOnlyItsOwnRow: the key is (item, node, owner).
func TestAnOwnersNextEventReplacesOnlyItsOwnRow(t *testing.T) {
	e := newEnv(t)
	seedPlacement(t, e)
	ownedAvailability(t, e, "lst-a-sel", "sel-x", 10, t0.Add(-30*time.Minute))
	ownedAvailability(t, e, "lst-a-sel", "sel-x", 4, t0.Add(-20*time.Minute))
	if got := nodeEvidence(t, e); got["fc-a"] != 34 {
		t.Fatalf("fc-a = %d, want 34 (the operator's 30 plus the owner's latest 4)", got["fc-a"])
	}
}

// TestAnOperatorOnlyNodeKeepsTheLegacyNumbers: an event without ownerRef is the
// operator's row, exactly as before (the worked example stays green).
func TestAnOperatorOnlyNodeKeepsTheLegacyNumbers(t *testing.T) {
	e := newEnv(t)
	seedPlacement(t, e)
	if got := nodeEvidence(t, e); got["fc-a"] != 30 || got["fc-b"] != 20 {
		t.Fatalf("evidence = %v, want the worked example 30 and 20", got)
	}
}
