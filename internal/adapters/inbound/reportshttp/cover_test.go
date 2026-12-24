package reportshttp_test

import (
	"net/http"
	"reflect"
	"testing"

	"github.com/claudioed/seller-inbound/internal/adapters/inbound/reportshttp"
	"github.com/claudioed/seller-inbound/internal/analytics/report"
)

func TestPerformanceReportCarriesTheLowCoverShare(t *testing.T) {
	r := &fakeReader{
		counts: []report.DayCounts{{Day: nov3, PlansConfirmed: 1}},
		covers: []report.DayCover{{Day: nov3, Assessed: 4, Low: 1}, {Day: nov3.AddDate(0, 0, 1), Assessed: 3, Low: 0}},
	}
	code, _, body := serve(t, &reportshttp.Server{Reader: r}, http.MethodGet, "/reports/seller-inbound-performance?from=2026-11-01&to=2026-11-07")
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	days := body["days"].([]any)
	if len(days) != 2 {
		t.Fatalf("days = %v, want the day of the plan and the day only the cover knows", days)
	}
	d1, d2 := days[0].(map[string]any), days[1].(map[string]any)
	got := []any{d1["assessed_items"], d1["low_cover_items"], d1["low_cover_share"], d2["day"], d2["assessed_items"], d2["low_cover_items"], d2["low_cover_share"]}
	if want := []any{4.0, 1.0, 0.25, "2026-11-04", 3.0, 0.0, 0.0}; !reflect.DeepEqual(got, want) {
		t.Fatalf("cover fields = %v, want %v", got, want)
	}
}

func TestPerformanceReportAnswersAnInternalErrorWhenTheCoverQueryFails(t *testing.T) {
	r := &fakeReader{err: dbDownError{}, failOn: "covers"}
	code, _, prob := serve(t, &reportshttp.Server{Reader: r}, http.MethodGet, "/reports/seller-inbound-performance")
	if code != http.StatusInternalServerError || prob["type"] != "internal-error" {
		t.Fatalf("got %d %v", code, prob)
	}
}

type dbDownError struct{}

func (dbDownError) Error() string { return "db down" }
