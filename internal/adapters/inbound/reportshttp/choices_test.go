package reportshttp_test

import (
	"net/http"
	"reflect"
	"testing"

	"github.com/claudioed/seller-inbound/internal/adapters/inbound/reportshttp"
	"github.com/claudioed/seller-inbound/internal/analytics/report"
)

func TestPerformanceReportCarriesThePlacementChoices(t *testing.T) {
	r := &fakeReader{
		counts:  []report.DayCounts{{Day: nov3, PlansConfirmed: 1}},
		choices: []report.DayChoices{{Day: nov3, Choices: 4, Optimized: 1, CoverageSum: 20000, CoverageCount: 3}, {Day: nov3.AddDate(0, 0, 1), Choices: 1}},
	}
	code, _, body := serve(t, &reportshttp.Server{Reader: r}, http.MethodGet, "/reports/seller-inbound-performance?from=2026-11-01&to=2026-11-07")
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	days := body["days"].([]any)
	if len(days) != 2 {
		t.Fatalf("days = %v, want the day of the plan and the day only the choices know", days)
	}
	d1, d2 := days[0].(map[string]any), days[1].(map[string]any)
	got := []any{d1["placement_choices"], d1["optimized_split_choices"], d1["optimized_split_share"], d1["mean_forecast_coverage_bps"],
		d2["day"], d2["placement_choices"], d2["optimized_split_share"], d2["mean_forecast_coverage_bps"]}
	if want := []any{4.0, 1.0, 0.25, 6666.67, "2026-11-04", 1.0, 0.0, nil}; !reflect.DeepEqual(got, want) {
		t.Fatalf("choice fields = %v, want %v", got, want)
	}
}

func TestPerformanceReportAnswersAnInternalErrorWhenTheChoiceQueryFails(t *testing.T) {
	r := &fakeReader{err: dbDownError{}, failOn: "choices"}
	code, _, prob := serve(t, &reportshttp.Server{Reader: r}, http.MethodGet, "/reports/seller-inbound-performance")
	if code != http.StatusInternalServerError || prob["type"] != "internal-error" {
		t.Fatalf("got %d %v", code, prob)
	}
}
