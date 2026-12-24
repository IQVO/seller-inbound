package kafka

import "github.com/claudioed/seller-inbound/internal/domain/forecast"

// forecastScoredData is the DemandForecastScored payload (ADR 0019). The week
// is the Monday as a UTC date.
type forecastScoredData struct {
	Method        string `json:"method"`
	RegionID      string `json:"regionId"`
	WeekStart     string `json:"weekStart"`
	ForecastUnits int    `json:"forecastUnits"`
	ActualUnits   int    `json:"actualUnits"`
	AbsErrorUnits int    `json:"absErrorUnits"`
	ItemCount     int    `json:"itemCount"`
	ScoredAt      string `json:"scoredAt"`
}

func forecastPayload(e forecast.DemandForecastScored) forecastScoredData {
	sc := e.Score
	return forecastScoredData{Method: sc.Method, RegionID: sc.RegionID, WeekStart: sc.WeekStart.UTC().Format("2006-01-02"),
		ForecastUnits: sc.ForecastUnits, ActualUnits: sc.ActualUnits, AbsErrorUnits: sc.AbsErrorUnits, ItemCount: sc.ItemCount,
		ScoredAt: ts(sc.ScoredAt)}
}
