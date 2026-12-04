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

// fastAPI is the API with the advisory on and a fast node fc-a (volume 1000)
// in reg-east with two items demanded and their unit volumes known.
func fastAPI(t *testing.T) *api {
	t.Helper()
	a := newAPIWith(t, slog.New(slog.DiscardHandler), usecases.Config{FastAssortmentEnabled: true})
	ctx := context.Background()
	for _, err := range []error{
		a.svc.ApplyNodeRegistered(ctx, "f1", requests.NodeRegistered{NodeID: "fc-a", NodeType: "FULFILLMENT_CENTER", Operator: "VENDOR", RegionID: "reg-east"}),
		a.svc.ApplyNodeActivated(ctx, "f2", requests.NodeLifecycle{NodeID: "fc-a"}),
		a.svc.ApplyNodeProfileDeclared(ctx, "f3", requests.NodeProfileDeclared{NodeID: "fc-a", ProfileRevision: 1, FastAssortmentVolumeDm3: 1000}),
		a.svc.ApplyFulfillmentReleased(ctx, "f4", requests.FulfillmentReleased{AssignmentID: "as-1", GroupNo: 1, NodeID: "fc-a", ReleasedAt: t0.Add(-time.Hour),
			Lines: []requests.ReleaseLine{{LineNo: 1, CatalogItemID: "item-1", Quantity: 280, OrderID: "ord-1"}, {LineNo: 2, CatalogItemID: "item-2", Quantity: 28, OrderID: "ord-1"}}}),
		a.store.AssortmentFacts().SaveItemVolume(ctx, "item-1", 1, t0),
		a.store.AssortmentFacts().SaveItemVolume(ctx, "item-2", 2, t0),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	return a
}

func TestFastAssortmentRoutes(t *testing.T) {
	a := fastAPI(t)
	p := a.mustCode(http.MethodPost, "/fast-assortment-plans", `{"nodeId":"fc-a"}`, 201)
	assertFastPlan(t, p)
	id := p["planId"].(string)
	if got := a.mustCode(http.MethodGet, "/fast-assortment-plans/"+id, "", 200); got["planId"] != id {
		t.Fatalf("get = %v", got)
	}
	a.do(http.MethodGet, "/fast-assortment-plans/ghost", "").problem(t, 404, "not-found")
}

func assertFastPlan(t *testing.T, p map[string]any) {
	t.Helper()
	want := map[string]any{"nodeId": "fc-a", "regionId": "reg-east", "method": "fast-assortment-v1", "basis": "demand-heat-v1",
		"volumeDm3": float64(1000), "coverDays": float64(7), "state": "SUGGESTED", "unknownVolumeItems": float64(0), "spreadOrders": float64(0)}
	for k, v := range want {
		if p[k] != v {
			t.Errorf("%s = %v, want %v", k, p[k], v)
		}
	}
	if _, has := p["supersededAt"]; has || p["planId"] == "" {
		t.Errorf("a suggested plan has an id and no supersededAt: %v", p)
	}
	items := p["items"].([]any)
	wantFirst := map[string]any{"rank": float64(1), "catalogItemId": "item-1", "coverUnits": float64(70), "footprintDm3": float64(70),
		"completedOrders": float64(0), "score": float64(70)}
	if len(items) != 2 || !reflect.DeepEqual(items[0], any(wantFirst)) {
		t.Errorf("items = %v", items)
	}
}

func TestFastAssortmentListRoute(t *testing.T) {
	a := fastAPI(t)
	id := a.mustCode(http.MethodPost, "/fast-assortment-plans", `{"nodeId":"fc-a"}`, 201)["planId"].(string)
	second := a.mustCode(http.MethodPost, "/fast-assortment-plans", `{"nodeId":"fc-a","coverDays":14}`, 201)
	list := a.mustCode(http.MethodGet, "/fast-assortment-plans?nodeId=fc-a", "", 200)
	got := list["items"].([]any)
	if len(got) != 2 || got[0].(map[string]any)["planId"] != second["planId"] || got[1].(map[string]any)["state"] != "SUPERSEDED" {
		t.Fatalf("list = %v", list)
	}
	if list["nextCursor"] != "" {
		t.Fatalf("nextCursor = %v", list["nextCursor"])
	}
	page := a.mustCode(http.MethodGet, "/fast-assortment-plans?limit=1", "", 200)
	cur, _ := page["nextCursor"].(string)
	if len(page["items"].([]any)) != 1 || cur == "" {
		t.Fatalf("page = %v", page)
	}
	rest := a.mustCode(http.MethodGet, "/fast-assortment-plans?limit=1&cursor="+cur, "", 200)
	if items := rest["items"].([]any); len(items) != 1 || items[0].(map[string]any)["planId"] != id {
		t.Fatalf("second page = %v", rest)
	}
}

func TestFastAssortmentCoverageRoute(t *testing.T) {
	a := fastAPI(t)
	id := a.mustCode(http.MethodPost, "/fast-assortment-plans", `{"nodeId":"fc-a"}`, 201)["planId"].(string)
	c := a.mustCode(http.MethodGet, "/fast-assortment-plans/"+id+"/coverage?from=2026-10-20&to=2026-10-24", "", 200)
	if c["planId"] != id || c["nodeId"] != "fc-a" || c["advisedUnitsAtNode"] != float64(308) || c["advisedUnitsInRegion"] != float64(308) ||
		c["hitRate"] != float64(1) || c["ordersWholeInPlan"] != float64(1) || c["ordersWholeInPlanAtNode"] != float64(1) || c["completedOrderShare"] != float64(1) ||
		c["from"] != "2026-10-20" || c["to"] != "2026-10-24" {
		t.Fatalf("coverage = %v", c)
	}
	empty := a.mustCode(http.MethodGet, "/fast-assortment-plans/"+id+"/coverage?from=2026-01-01&to=2026-01-31", "", 200)
	if _, has := empty["hitRate"]; has {
		t.Fatalf("a rate without a denominator is omitted: %v", empty)
	}
	for _, q := range []string{"?from=bogus", "?to=2026-13-40", "?from=2026-10-24&to=2026-10-20", "?from=2026-01-01&to=2026-12-31"} {
		a.do(http.MethodGet, "/fast-assortment-plans/"+id+"/coverage"+q, "").problem(t, 422, "validation-failed")
	}
	a.do(http.MethodGet, "/fast-assortment-plans/ghost/coverage", "").problem(t, 404, "not-found")
}

func TestFastAssortmentValidationAndSwitch(t *testing.T) {
	a := fastAPI(t)
	for _, body := range []string{``, `{}`, `{"nodeId":"fc-a","coverDays":29}`, `{"nodeId":"fc-a","coverDays":-1}`, `{"nodeId":"fc-a","basis":"magic"}`, `{"nodeId":"fc-a","extra":1}`} {
		a.do(http.MethodPost, "/fast-assortment-plans", body).problem(t, 422, "validation-failed")
	}
	a.do(http.MethodPost, "/fast-assortment-plans", `{"nodeId":"ghost"}`).problem(t, 404, "not-found")
	a.do(http.MethodGet, "/fast-assortment-plans?limit=0", "").problem(t, 422, "validation-failed")
	a.do(http.MethodGet, "/fast-assortment-plans?cursor=junk", "").problem(t, 422, "validation-failed")
	a.do(http.MethodGet, "/fast-assortment-plans?cursor=bogus|x", "").problem(t, 422, "validation-failed")

	off := newAPI(t) // the switch is off by default
	off.do(http.MethodPost, "/fast-assortment-plans", `{"nodeId":"n-1"}`).problem(t, 409, "node-not-fast")
	if list := off.mustCode(http.MethodGet, "/fast-assortment-plans", "", 200); len(list["items"].([]any)) != 0 {
		t.Fatalf("list = %v, want empty", list)
	}
}
