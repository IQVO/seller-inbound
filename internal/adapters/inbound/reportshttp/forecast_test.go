package reportshttp_test

import (
	"errors"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/adapters/inbound/reportshttp"
	"github.com/claudioed/seller-inbound/internal/analytics/report"
)

var mon = time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)

func TestForecastAccuracyReport(t *testing.T) {
	r := &fakeReader{
		scores: []report.WeekRegionScore{
			{WeekStart: mon, RegionID: "reg-east", ForecastUnits: 140, ActualUnits: 152, AbsErrorUnits: 18, ItemCount: 12},
			{WeekStart: mon, RegionID: "reg-west", ForecastUnits: 5, ActualUnits: 0, AbsErrorUnits: 5, ItemCount: 1},
		},
		placement: []report.WeekPlacement{{WeekStart: mon, Advisories: 4, Hits: 3}},
	}
	code, ct, body := serve(t, &reportshttp.Server{Reader: r}, http.MethodGet, "/reports/forecast-accuracy?from=2026-12-01&to=2026-12-31")
	if code != http.StatusOK || ct != "application/json" {
		t.Fatalf("status %d content-type %s", code, ct)
	}
	want := map[string]any{"from": "2026-12-01", "to": "2026-12-31", "method": "seasonal-calendar-v1",
		"forecast": []any{
			map[string]any{"week_start": "2026-12-14", "region_id": "reg-east", "forecast_units": 140.0, "actual_units": 152.0, "wape": 18.0 / 152.0, "items": 12.0},
			map[string]any{"week_start": "2026-12-14", "region_id": "reg-west", "forecast_units": 5.0, "actual_units": 0.0, "wape": nil, "items": 1.0},
		},
		"placement": []any{map[string]any{"week_start": "2026-12-14", "placement_advisories_with_suggestions": 4.0, "placement_hits": 3.0, "placement_hit_rate": 0.75}},
	}
	if !reflect.DeepEqual(body, want) {
		t.Fatalf("body = %v\nwant %v", body, want)
	}
	if !r.asked.From.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) || !r.asked.To.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("asked range = %+v, want [12-01, 01-01)", r.asked)
	}
}

func TestForecastAccuracyReportIsEmptyArraysAndRefusesABadRange(t *testing.T) {
	_, _, body := serve(t, &reportshttp.Server{Reader: &fakeReader{}}, http.MethodGet, "/reports/forecast-accuracy")
	if f, ok := body["forecast"].([]any); !ok || len(f) != 0 {
		t.Errorf("forecast = %#v, want []", body["forecast"])
	}
	if p, ok := body["placement"].([]any); !ok || len(p) != 0 {
		t.Errorf("placement = %#v, want []", body["placement"])
	}
	code, ct, prob := serve(t, &reportshttp.Server{Reader: &fakeReader{}}, http.MethodGet, "/reports/forecast-accuracy?from=2026-12-31&to=2026-12-01")
	if code != http.StatusBadRequest || ct != "application/problem+json" || prob["type"] != "invalid-report-range" {
		t.Fatalf("got %d %s %v", code, ct, prob)
	}
}

func TestForecastAccuracyReportAnswersAnInternalErrorWhenAQueryFails(t *testing.T) {
	for _, on := range []string{"scores", "placement"} {
		r := &fakeReader{err: errors.New("db down"), failOn: on}
		code, _, prob := serve(t, &reportshttp.Server{Reader: r}, http.MethodGet, "/reports/forecast-accuracy")
		if code != http.StatusInternalServerError || prob["type"] != "internal-error" || prob["detail"] == "db down" {
			t.Errorf("%s: got %d %v", on, code, prob)
		}
	}
}
