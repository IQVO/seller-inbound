package http_test

import (
	"net/http"
	"reflect"
	"testing"
)

func outlookAPI(t *testing.T) *api {
	t.Helper()
	a := newAPI(t)
	a.seller()
	declareVolume(t, a, 1000)
	a.mustCode(http.MethodPost, "/inbound-plans", volBody(3, 100), 201) // reserves 300 dm3 in 2026-10
	return a
}

// TestCapacityOutlookIsOptInByQuery pins ADR 0021: without outlook=true the
// answer is byte-identical to the legacy one.
func TestCapacityOutlookIsOptInByQuery(t *testing.T) {
	a := outlookAPI(t)
	legacy := a.do(http.MethodGet, "/sellers/S-1/capacity-allocations", "")
	for _, q := range []string{"?outlook=false", "?outlook="} {
		if got := a.do(http.MethodGet, "/sellers/S-1/capacity-allocations"+q, ""); got.body != legacy.body || got.code != 200 {
			t.Fatalf("%q: body differs from the legacy one:\n%s\n%s", q, got.body, legacy.body)
		}
	}
	if _, has := legacy.json(t)["outlook"]; has {
		t.Fatalf("legacy answer carries an outlook: %s", legacy.body)
	}
}

// TestCapacityOutlookCarriesThreeMonthsFlat: the same body gains `outlook`,
// three months, the declared figure carried flat.
func TestCapacityOutlookCarriesThreeMonthsFlat(t *testing.T) {
	a := outlookAPI(t)
	got := a.mustCode(http.MethodGet, "/sellers/S-1/capacity-allocations?outlook=true", "", 200)
	if got["month"] != "2026-10" || len(got["items"].([]any)) != 1 {
		t.Fatalf("the allocation part must stay as is: %v", got)
	}
	months := got["outlook"].(map[string]any)["months"].([]any)
	if len(months) != 3 {
		t.Fatalf("months = %v", months)
	}
	cur := months[0].(map[string]any)
	node := cur["nodes"].([]any)[0].(map[string]any)
	want := map[string]any{"nodeId": "n-1", "limitDm3": 1000.0, "reservedDm3": 300.0, "basis": "DECLARED_FLAT"}
	if cur["month"] != "2026-10" || cur["kind"] != "CURRENT" || !reflect.DeepEqual(node, want) {
		t.Fatalf("current month = %v (no history: expectedDm3 and headroomDm3 are omitted)", cur)
	}
	next := months[1].(map[string]any)
	est := next["nodes"].([]any)[0].(map[string]any)
	if next["month"] != "2026-11" || next["kind"] != "ESTIMATE" || est["reservedDm3"] != 0.0 || est["limitDm3"] != 1000.0 {
		t.Fatalf("estimate month = %v", next)
	}
}

func TestCapacityOutlookRefusals(t *testing.T) {
	a := newAPI(t)
	a.seller()
	a.do(http.MethodGet, "/sellers/S-1/capacity-allocations?outlook=maybe", "").problem(t, 422, "validation-failed")
	a.do(http.MethodGet, "/sellers/nobody/capacity-allocations?outlook=true", "").problem(t, 404, "not-found")
}
