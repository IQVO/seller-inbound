package http_test

import (
	"net/http"
	"testing"
)

func TestCalendarEntryRoutes(t *testing.T) {
	a := newAPI(t)
	body := `{"kind":"DEAL_EVENT","regionId":"reg-east","startDate":"2026-11-27","endDate":"2026-11-30","liftBps":30000}`
	e := a.mustCode(http.MethodPost, "/demand-calendar-entries", body, 201)
	if e["state"] != "ACTIVE" || e["revision"] != float64(1) || e["liftBps"] != float64(30000) || e["startDate"] != "2026-11-27" ||
		e["regionId"] != "reg-east" || e["retiredAt"] != nil || e["entryId"] == "" {
		t.Fatalf("entry = %v", e)
	}
	id := e["entryId"].(string)
	a.mustCode(http.MethodPost, "/demand-calendar-entries", `{"kind":"HOLIDAY","startDate":"2026-12-25","endDate":"2026-12-25","liftBps":15000}`, 201)

	list := a.mustCode(http.MethodGet, "/demand-calendar-entries?regionId=reg-west&state=ACTIVE", "", 200)
	if items := list["items"].([]any); len(items) != 1 || items[0].(map[string]any)["kind"] != "HOLIDAY" || items[0].(map[string]any)["regionId"] != nil {
		t.Fatalf("a region sees its own entries and the global ones: %v", list)
	}
	r := a.mustCode(http.MethodPost, "/demand-calendar-entries/"+id+"/retirements", "", 200)
	if r["state"] != "RETIRED" || r["revision"] != float64(2) || r["retiredAt"] == nil {
		t.Fatalf("retired = %v", r)
	}
	a.do(http.MethodPost, "/demand-calendar-entries/"+id+"/retirements", "").problem(t, 409, "illegal-transition")
	a.do(http.MethodPost, "/demand-calendar-entries/ghost/retirements", "").problem(t, 404, "not-found")
	if l := a.mustCode(http.MethodGet, "/demand-calendar-entries?state=RETIRED", "", 200); len(l["items"].([]any)) != 1 {
		t.Fatalf("retired = %v", l)
	}
}

func TestCalendarEntryValidation(t *testing.T) {
	a := newAPI(t)
	for _, body := range []string{
		`{"kind":"SALE","startDate":"2026-11-27","endDate":"2026-11-30","liftBps":30000}`,
		`{"kind":"HOLIDAY","startDate":"2026-11-27","endDate":"2026-11-30","liftBps":0}`,
		`{"kind":"HOLIDAY","startDate":"2026-11-27","endDate":"2026-11-26","liftBps":20000}`,
		`{"kind":"HOLIDAY","startDate":"27/11/2026","endDate":"2026-11-30","liftBps":20000}`,
		`{"kind":"HOLIDAY","startDate":"2026-11-27","endDate":"2026-11-30","liftBps":20000,"extra":1}`,
		``,
	} {
		a.do(http.MethodPost, "/demand-calendar-entries", body).problem(t, 422, "validation-failed")
	}
	a.do(http.MethodGet, "/demand-calendar-entries?state=BOGUS", "").problem(t, 422, "validation-failed")
}

func TestForecastRouteAnswersEmptyWhenNothingWasComputed(t *testing.T) {
	a := newAPI(t)
	got := a.mustCode(http.MethodGet, "/demand-forecasts?catalogItemId=item-1&from=2026-10-19&to=2026-12-28", "", 200)
	if items, ok := got["items"].([]any); !ok || len(items) != 0 {
		t.Fatalf("forecasts = %v, want an empty items array", got)
	}
	a.mustCode(http.MethodGet, "/demand-forecasts?catalogItemId=item-1", "", 200) // defaults: the current week, 13 weeks
	for _, q := range []string{"", "?catalogItemId=item-1&from=bogus", "?catalogItemId=item-1&to=2026-13-40",
		"?catalogItemId=item-1&from=2026-12-28&to=2026-10-19", "?catalogItemId=item-1&from=2026-01-05&to=2026-12-28"} {
		a.do(http.MethodGet, "/demand-forecasts"+q, "").problem(t, 422, "validation-failed")
	}
}

func TestPlacementPlanBasisField(t *testing.T) {
	a := newAPI(t)
	a.seller()
	p := a.mustCode(http.MethodPost, "/placement-plans", `{"sellerId":"S-1","catalogItemId":"item-1","coverDays":14,"basis":"demand-forecast-v1"}`, 201)
	if p["basis"] != "demand-heat-v1" {
		t.Fatalf("no forecast rows: the plan records the basis it used, got %v", p["basis"])
	}
	a.do(http.MethodPost, "/placement-plans", `{"sellerId":"S-1","catalogItemId":"item-1","basis":"magic"}`).problem(t, 422, "validation-failed")
}
