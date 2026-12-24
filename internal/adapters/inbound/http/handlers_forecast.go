package http

import (
	"net/http"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/views"
	"github.com/claudioed/seller-inbound/internal/domain/forecast"
)

type forecastRowOut struct {
	Method           string `json:"method"`
	CatalogItemID    string `json:"catalogItemId"`
	RegionID         string `json:"regionId"`
	WeekStart        string `json:"weekStart"`
	ForecastUnits    int    `json:"forecastUnits"`
	CalendarRevision int64  `json:"calendarRevision"`
	ComputedAt       string `json:"computedAt"`
}

func forecastOut(r views.ForecastRow) forecastRowOut {
	return forecastRowOut{Method: r.Method, CatalogItemID: r.CatalogItemID, RegionID: r.RegionID,
		WeekStart: r.WeekStart.UTC().Format(dateLayout), ForecastUnits: r.ForecastUnits,
		CalendarRevision: r.CalendarRevision, ComputedAt: r.ComputedAt.UTC().Format(time.RFC3339)}
}

// handleListDemandForecasts answers GET /demand-forecasts (ADR 0019): the
// stored rows of one item; from defaults to the current week, to to 13 weeks
// after from.
func (s *Server) handleListDemandForecasts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from := forecast.WeekStart(time.Now())
	var err error
	if raw := q.Get("from"); raw != "" {
		if from, err = parseDate("from", raw); err != nil {
			writeError(w, r, err)
			return
		}
	}
	to := forecast.WeekStart(from).AddDate(0, 0, 7*forecast.HorizonWeeks)
	if raw := q.Get("to"); raw != "" {
		if to, err = parseDate("to", raw); err != nil {
			writeError(w, r, err)
			return
		}
	}
	rows, err := s.Service.ListDemandForecasts(r.Context(), q.Get("catalogItemId"), q.Get("regionId"), from, to)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]forecastRowOut, len(rows))
	for i, row := range rows {
		out[i] = forecastOut(row)
	}
	writeJSON(w, http.StatusOK, struct {
		Items []forecastRowOut `json:"items"`
	}{out})
}
