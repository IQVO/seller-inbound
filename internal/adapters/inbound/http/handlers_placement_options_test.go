package http_test

import (
	"context"
	"log/slog"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/application/usecases"
)

// optionsAPI is the worked placement example (advice fc-a 12, fc-b 8) with a
// cross-dock ixd-1, and a plan at ixd-1.
func optionsAPI(t *testing.T, enabled bool) (*api, string) {
	t.Helper()
	a := newAPIWith(t, slog.New(slog.DiscardHandler), usecases.Config{PlacementOptionsEnabled: enabled})
	ctx := context.Background()
	steps := []error{a.svc.ApplyNodeRegistered(ctx, "o0", requests.NodeRegistered{NodeID: "ixd-1", NodeType: "INBOUND_CROSS_DOCK", Operator: "VENDOR", RegionID: "reg-east"}),
		a.svc.ApplyNodeActivated(ctx, "o1", requests.NodeLifecycle{NodeID: "ixd-1"})}
	for _, id := range []string{"fc-a", "fc-b"} {
		steps = append(steps, a.svc.ApplyNodeRegistered(ctx, "r-"+id, requests.NodeRegistered{NodeID: id, NodeType: "FULFILLMENT_CENTER", Operator: "VENDOR", RegionID: "reg-east"}),
			a.svc.ApplyNodeActivated(ctx, "a-"+id, requests.NodeLifecycle{NodeID: id}))
	}
	steps = append(steps,
		a.svc.ApplyFulfillmentReleased(ctx, "o2", requests.FulfillmentReleased{AssignmentID: "as-1", GroupNo: 1, NodeID: "fc-a", ReleasedAt: t0.Add(-time.Hour),
			Lines: []requests.ReleaseLine{{LineNo: 1, CatalogItemID: "item-1", Quantity: 140}}}),
		a.svc.ApplyListingAvailabilityChanged(ctx, "o3", requests.ListingAvailabilityChanged{ListingID: "l-a", CatalogItemID: "item-1", NodeID: "fc-a", AvailableQty: 30, AsOf: t0.Add(-time.Minute)}),
		a.svc.ApplyListingAvailabilityChanged(ctx, "o4", requests.ListingAvailabilityChanged{ListingID: "l-b", CatalogItemID: "item-1", NodeID: "fc-b", AvailableQty: 20, AsOf: t0.Add(-time.Minute)}))
	for _, err := range steps {
		if err != nil {
			t.Fatal(err)
		}
	}
	a.mustCode(http.MethodPost, "/sellers", `{"sellerId":"S-1","name":"Acme Goods"}`, 201)
	plan := a.mustCode(http.MethodPost, "/inbound-plans", `{"sellerId":"S-1","destinationNodeId":"ixd-1","packingOption":"INDIVIDUAL",
		"lines":[{"catalogItemId":"item-1","gtin":"00614141000012","qtyEaches":80}]}`, 201)
	return a, plan["planId"].(string)
}

func TestPlacementOptionsRoutesAreDarkByDefault(t *testing.T) {
	a, id := optionsAPI(t, false)
	a.do(http.MethodGet, "/inbound-plans/"+id+"/placement-options", "").problem(t, 404, "not-found")
	a.do(http.MethodPost, "/inbound-plans/"+id+"/placement-confirmation", `{"optionId":"CURRENT"}`).problem(t, 404, "not-found")
	if got := a.mustCode(http.MethodGet, "/inbound-plans/"+id, "", 200); got["destinationNodeId"] != "ixd-1" || got["state"] != "DRAFT" {
		t.Fatalf("plan = %v", got)
	}
}

func TestPlacementOptionsRoute(t *testing.T) {
	a, id := optionsAPI(t, true)
	got := a.mustCode(http.MethodGet, "/inbound-plans/"+id+"/placement-options", "", 200)
	if got["planId"] != id || got["basis"] != "demand-heat-v1" {
		t.Fatalf("body = %v", got)
	}
	opts := got["options"].([]any)
	first := opts[0].(map[string]any)
	want := map[string]any{"optionId": "OPTIMIZED_SPLIT:ixd-1", "kind": "OPTIMIZED_SPLIT", "placementOption": "NETWORK_SPLIT", "destinationNodeId": "ixd-1",
		"effortBand": "MEDIUM", "forecastCoverageBps": float64(10000), "capacityEnforced": false, "current": false,
		"recipientNodeIds": []any{"fc-a", "fc-b"}, "coveredRegions": []any{"reg-east"}}
	if !reflect.DeepEqual(first, want) {
		t.Fatalf("first option = %v\nwant %v", first, want)
	}
	if len(opts) != 3 || opts[2].(map[string]any)["current"] != true {
		t.Fatalf("options = %v", opts)
	}
	a.do(http.MethodGet, "/inbound-plans/ghost/placement-options", "").problem(t, 404, "not-found")
}

func TestPlacementConfirmationRoute(t *testing.T) {
	a, id := optionsAPI(t, true)
	got := a.mustCode(http.MethodPost, "/inbound-plans/"+id+"/placement-confirmation", `{"optionId":"BEST_SINGLE:fc-a"}`, 200)
	plan := got["plan"].(map[string]any)
	if got["optionId"] != "BEST_SINGLE:fc-a" || got["rehomed"] != true || got["kind"] != "BEST_SINGLE" || got["effortBand"] != "LOW" ||
		plan["destinationNodeId"] != "fc-a" || plan["state"] != "DRAFT" {
		t.Fatalf("body = %v", got)
	}
	a.do(http.MethodPost, "/inbound-plans/"+id+"/placement-confirmation", `{"optionId":"BEST_SINGLE:fc-zzz"}`).problem(t, 409, "placement-option-stale")
	a.do(http.MethodPost, "/inbound-plans/"+id+"/placement-confirmation", `{"optionId":"nope"}`).problem(t, 422, "validation-failed")
	a.do(http.MethodPost, "/inbound-plans/"+id+"/placement-confirmation", `{}`).problem(t, 422, "validation-failed")
	a.mustCode(http.MethodPost, "/inbound-plans/"+id+"/confirmations", "", 200)
	a.do(http.MethodPost, "/inbound-plans/"+id+"/placement-confirmation", `{"optionId":"CURRENT"}`).problem(t, 409, "illegal-transition")
}
