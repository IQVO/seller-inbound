package usecases

import (
	"context"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/domain/forecast"
	"github.com/claudioed/seller-inbound/internal/domain/network"
	"github.com/claudioed/seller-inbound/internal/domain/placementplan"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// resolveBasis picks the basis the command asks for: its own, else the
// service default, else demand-heat-v1 (ADR 0019).
func (s *Service) resolveBasis(asked string) (string, error) {
	basis := asked
	if basis == "" {
		basis = s.cfg.PlacementBasisDefault
	}
	switch basis {
	case "", placementplan.Basis:
		return placementplan.Basis, nil
	case placementplan.BasisForecast:
		return basis, nil
	default:
		return "", shared.Invalid("basis must be %s or %s", placementplan.Basis, placementplan.BasisForecast)
	}
}

// demandForBasis answers the basis the plan REALLY uses, the days its demand
// spans and the per-region demand. demand-forecast-v1 replaces the heat of the
// observation window by the forecast over the cover horizon; an item with no
// forecast row falls back to demand-heat-v1 and the plan says so.
func (s *Service) demandForBasis(ctx context.Context, basis string, in requests.ComputePlacementPlan,
	heat []network.RegionHeat, now time.Time) (string, int, []network.RegionHeat, error) {
	heatDays := int(network.ObservationWindow / (24 * time.Hour))
	if basis != placementplan.BasisForecast {
		return placementplan.Basis, heatDays, heat, nil
	}
	first := forecast.WeekStart(now)
	end := now.UTC().Truncate(24*time.Hour).AddDate(0, 0, in.CoverDays)
	rows, err := s.d.Forecasts.Forecasts(ctx, forecast.Method, in.CatalogItemID, "", first, forecast.WeekStart(end).AddDate(0, 0, weekDays))
	if err != nil {
		return "", 0, nil, err
	}
	byRegion := map[string]map[time.Time]int{}
	var order []string
	for _, r := range rows { // ordered by region
		if byRegion[r.RegionID] == nil {
			byRegion[r.RegionID] = map[time.Time]int{}
			order = append(order, r.RegionID)
		}
		byRegion[r.RegionID][r.WeekStart] = r.ForecastUnits
	}
	var out []network.RegionHeat
	for _, region := range order {
		if forecast.HasRow(byRegion[region], now, in.CoverDays) {
			out = append(out, network.RegionHeat{RegionID: region, DemandUnits: forecast.HorizonUnits(byRegion[region], now, in.CoverDays)})
		}
	}
	if len(out) == 0 {
		return placementplan.Basis, heatDays, heat, nil
	}
	return placementplan.BasisForecast, in.CoverDays, out, nil
}
