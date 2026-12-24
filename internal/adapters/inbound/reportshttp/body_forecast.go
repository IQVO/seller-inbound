package reportshttp

import (
	"net/http"

	"github.com/claudioed/seller-inbound/internal/analytics/report"
)

// Wire bodies of GET /reports/forecast-accuracy (snake_case, ADR 0019).

type forecastAccuracyBody struct {
	WeekStart     string   `json:"week_start"`
	RegionID      string   `json:"region_id"`
	ForecastUnits int      `json:"forecast_units"`
	ActualUnits   int      `json:"actual_units"`
	WAPE          *float64 `json:"wape"`
	Items         int      `json:"items"`
}

type placementHitBody struct {
	WeekStart                          string   `json:"week_start"`
	PlacementAdvisoriesWithSuggestions int      `json:"placement_advisories_with_suggestions"`
	PlacementHits                      int      `json:"placement_hits"`
	PlacementHitRate                   *float64 `json:"placement_hit_rate"`
}

type forecastReportBody struct {
	From      string                 `json:"from"`
	To        string                 `json:"to"`
	Method    string                 `json:"method"`
	Forecast  []forecastAccuracyBody `json:"forecast"`
	Placement []placementHitBody     `json:"placement"`
}

func forecastReport(rg report.Range, acc []report.AccuracyRow, pl []report.PlacementRow) forecastReportBody {
	out := forecastReportBody{From: rg.FirstDay(), To: rg.LastDay(), Method: report.ForecastMethod(),
		Forecast: make([]forecastAccuracyBody, 0, len(acc)), Placement: make([]placementHitBody, 0, len(pl))}
	for _, a := range acc {
		out.Forecast = append(out.Forecast, forecastAccuracyBody{WeekStart: report.FormatDay(a.WeekStart), RegionID: a.RegionID,
			ForecastUnits: a.ForecastUnits, ActualUnits: a.ActualUnits, WAPE: a.WAPE, Items: a.Items})
	}
	for _, p := range pl {
		out.Placement = append(out.Placement, placementHitBody{WeekStart: report.FormatDay(p.WeekStart),
			PlacementAdvisoriesWithSuggestions: p.Advisories, PlacementHits: p.Hits, PlacementHitRate: p.HitRate})
	}
	return out
}

// handleForecastAccuracy answers GET /reports/forecast-accuracy: the WAPE of
// each scored (week, region) and the placement hit rate per week (ADR 0019).
func (s *Server) handleForecastAccuracy(w http.ResponseWriter, r *http.Request) {
	rg, ok := s.parseRange(w, r)
	if !ok {
		return
	}
	scores, err := s.Reader.ForecastScores(r.Context(), rg)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	weeks, err := s.Reader.PlacementWeeks(r.Context(), rg)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, forecastReport(rg, report.AccuracyRows(scores), report.PlacementRows(weeks)))
}
