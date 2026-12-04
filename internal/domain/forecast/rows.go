package forecast

import (
	"fmt"
	"time"

	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// WeeklyDemand is the released units of one (item, region) in one ISO week:
// the fact the method reads from the demand view.
type WeeklyDemand struct {
	CatalogItemID string
	RegionID      string
	WeekStart     time.Time
	Units         int
}

// StoredRow is one row of demand_forecast_view.
type StoredRow struct {
	Method           string
	CatalogItemID    string
	RegionID         string
	WeekStart        time.Time
	ForecastUnits    int
	CalendarRevision int64
	ComputedAt       time.Time
}

// ScoreRow is one row of demand_forecast_scores: how good the forecast of one
// (method, region, week) turned out to be.
type ScoreRow struct {
	Method        string
	RegionID      string
	WeekStart     time.Time
	ForecastUnits int
	ActualUnits   int
	AbsErrorUnits int
	ItemCount     int
	ScoredAt      time.Time
}

// ScoreID is the deterministic id of a score: replays of the same week dedupe.
func (s ScoreRow) ScoreID() string {
	return fmt.Sprintf("%s:%s:%s", s.Method, s.RegionID, s.WeekStart.UTC().Format("2006-01-02"))
}

// Entity is the CloudEvents entity segment of DemandForecastScored.
const Entity = "demandforecast"

// DemandForecastScored is the analytics-only fact raised once per scored
// (method, region, week). Its subject is the score id.
type DemandForecastScored struct {
	shared.Header
	Score ScoreRow
}

// EventName returns "DemandForecastScored".
func (DemandForecastScored) EventName() string { return "DemandForecastScored" }

// Entity returns "demandforecast".
func (DemandForecastScored) Entity() string { return Entity }

// SubjectID returns the score id.
func (e DemandForecastScored) SubjectID() string { return e.Score.ScoreID() }

var _ shared.Event = DemandForecastScored{}

// NewScored builds the event of a score.
func NewScored(s ScoreRow) DemandForecastScored {
	return DemandForecastScored{Header: shared.Header{Version: 1, At: s.ScoredAt}, Score: s}
}
