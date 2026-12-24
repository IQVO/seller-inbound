package usecases

import (
	"context"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/application/views"
	"github.com/claudioed/seller-inbound/internal/domain/fastassortment"
	"github.com/claudioed/seller-inbound/internal/domain/forecast"
	"github.com/claudioed/seller-inbound/internal/domain/inboundplan"
	"github.com/claudioed/seller-inbound/internal/domain/network"
	"github.com/claudioed/seller-inbound/internal/domain/placementplan"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// maxCoverageDays bounds the window of the coverage measure.
const maxCoverageDays = 90

// recordItemVolumes keeps the seller-declared unit volume of every plan line
// that declares one: the only volume the advisory knows per item (ADR 0020).
func (s *Service) recordItemVolumes(ctx context.Context, lines []inboundplan.Line, at time.Time) error {
	if s.d.Assortment == nil {
		return nil
	}
	for _, l := range lines {
		if l.UnitVolumeDm3 > 0 {
			if err := s.d.Assortment.SaveItemVolume(ctx, l.CatalogItemID, l.UnitVolumeDm3, at); err != nil {
				return err
			}
		}
	}
	return nil
}

func fastPlanView(p *fastassortment.Plan) views.FastAssortmentPlan {
	sn := p.Snapshot()
	items := make([]views.FastAssortmentItem, len(sn.Items))
	for i, it := range sn.Items {
		items[i] = views.FastAssortmentItem(it)
	}
	return views.FastAssortmentPlan{PlanID: string(sn.ID), NodeID: sn.NodeID, RegionID: sn.RegionID, Method: sn.Method, Basis: sn.Basis,
		VolumeDm3: sn.VolumeDm3, CoverDays: sn.CoverDays, Items: items, UnknownVolumeItems: sn.UnknownVolumeItems,
		SpreadOrders: sn.SpreadOrders, State: string(sn.State), CreatedAt: sn.CreatedAt, SupersededAt: sn.SupersededAt}
}

// fastVolume is the fast assortment volume of the node: its own declaration,
// else the one this context was configured with; 0 = not a fast node.
func (s *Service) fastVolume(n network.Node) int {
	if n.FastAssortmentVolumeDm3 > 0 {
		return n.FastAssortmentVolumeDm3
	}
	return s.cfg.FastAssortmentVolumes[n.ID]
}

// withDefaultCover validates the command and applies the default cover days.
func withDefaultCover(in requests.ComputeFastAssortmentPlan) (requests.ComputeFastAssortmentPlan, error) {
	if !shared.ValidID(in.NodeID) {
		return in, shared.Invalid("nodeId must be a valid id")
	}
	if in.CoverDays == 0 {
		in.CoverDays = fastassortment.DefaultCoverDays
	}
	if in.CoverDays < fastassortment.MinCoverDays || in.CoverDays > fastassortment.MaxCoverDays {
		return in, shared.Invalid("coverDays must be between %d and %d", fastassortment.MinCoverDays, fastassortment.MaxCoverDays)
	}
	return in, nil
}

// ComputeFastAssortmentPlan is the compute command of ADR 0020: it reads the
// demand view of the node's region, builds the ranked assortment within the
// node's fast volume, supersedes the node's previous plan and records the new
// one with its FastAssortmentSuggested event. A node that is not a fast node
// (switch off, no volume, not an ACTIVE vendor FC) answers ErrNodeNotFast and
// changes nothing.
func (s *Service) ComputeFastAssortmentPlan(ctx context.Context, in requests.ComputeFastAssortmentPlan) (views.FastAssortmentPlan, error) {
	in, err := withDefaultCover(in)
	if err != nil {
		return views.FastAssortmentPlan{}, err
	}
	basis, err := s.resolveBasis(in.Basis)
	if err != nil {
		return views.FastAssortmentPlan{}, err
	}
	var out views.FastAssortmentPlan
	err = s.atomically(ctx, func(ctx context.Context) error {
		node, err := s.d.Nodes.Get(ctx, in.NodeID)
		if err != nil {
			return err
		}
		volume := s.fastVolume(node)
		if !s.cfg.FastAssortmentEnabled || volume == 0 || !node.IsPlacementCandidate() || node.RegionID == "" {
			return ports.ErrNodeNotFast
		}
		now := s.d.Clock.Now()
		sel, usedBasis, spread, err := s.selectAssortment(ctx, node, volume, in.CoverDays, basis, now)
		if err != nil {
			return err
		}
		if err := s.supersedeFastPlan(ctx, node.ID, now); err != nil {
			return err
		}
		p, evs, err := fastassortment.Compute(fastassortment.NewPlan{ID: fastassortment.ID(s.d.IDs.NewID("fap")), NodeID: node.ID,
			RegionID: node.RegionID, VolumeDm3: volume, CoverDays: in.CoverDays, Basis: usedBasis, Items: sel.Items,
			UnknownVolumeItems: sel.UnknownVolumeItems, SpreadOrders: spread}, now)
		if err != nil {
			return err
		}
		if err := s.d.FastPlans.Save(ctx, p); err != nil {
			return err
		}
		if err := s.d.Outbox.Append(ctx, evs...); err != nil {
			return err
		}
		out = fastPlanView(p)
		return nil
	})
	return out, err
}

// selectAssortment reads the facts and runs the pure method. It answers the
// basis the plan REALLY uses (an asked forecast basis without a forecast row
// falls back to demand-heat-v1) and the orders skipped for spanning regions.
func (s *Service) selectAssortment(ctx context.Context, node network.Node, volume, coverDays int, basis string, now time.Time) (fastassortment.Selection, string, int, error) {
	windowStart := now.Add(-network.ObservationWindow)
	units, err := s.d.Assortment.RegionItemDemand(ctx, node.RegionID, windowStart)
	if err != nil {
		return fastassortment.Selection{}, "", 0, err
	}
	usedBasis, windowDays := fastassortment.BasisHeat, fastassortment.WindowDays
	if basis == placementplan.BasisForecast {
		fc, err := s.forecastUnits(ctx, node.RegionID, coverDays, now)
		if err != nil {
			return fastassortment.Selection{}, "", 0, err
		}
		if len(fc) > 0 {
			units, usedBasis, windowDays = fc, fastassortment.BasisForecast, coverDays
		}
	}
	ids := make([]string, len(units))
	for i, u := range units {
		ids[i] = u.CatalogItemID
	}
	volumes, err := s.d.Assortment.ItemVolumes(ctx, ids)
	if err != nil {
		return fastassortment.Selection{}, "", 0, err
	}
	cands := make([]fastassortment.Candidate, len(units))
	for i, u := range units {
		cands[i] = fastassortment.Candidate{CatalogItemID: u.CatalogItemID, WindowUnits: u.Units, UnitVolumeDm3: volumes[u.CatalogItemID]}
	}
	lines, err := s.d.Assortment.OrderLines(ctx, node.RegionID, windowStart, now)
	if err != nil {
		return fastassortment.Selection{}, "", 0, err
	}
	orders, spread := fastassortment.BuildOrders(lines, node.RegionID)
	sel := fastassortment.Select(fastassortment.Input{Candidates: cands, Orders: orders, VolumeDm3: volume, CoverDays: coverDays, WindowDays: windowDays})
	return sel, usedBasis, spread, nil
}

// forecastUnits answers, per item of the region, the forecast units over the
// cover horizon, for the items that have a forecast row (ADR 0019), most
// demanded first.
func (s *Service) forecastUnits(ctx context.Context, regionID string, coverDays int, now time.Time) ([]fastassortment.ItemUnits, error) {
	first := forecast.WeekStart(now)
	end := now.UTC().Truncate(24*time.Hour).AddDate(0, 0, coverDays)
	rows, err := s.d.Forecasts.Forecasts(ctx, forecast.Method, "", regionID, first, forecast.WeekStart(end).AddDate(0, 0, weekDays))
	if err != nil {
		return nil, err
	}
	byItem := map[string]map[time.Time]int{}
	var order []string
	for _, r := range rows {
		if byItem[r.CatalogItemID] == nil {
			byItem[r.CatalogItemID] = map[time.Time]int{}
			order = append(order, r.CatalogItemID)
		}
		byItem[r.CatalogItemID][r.WeekStart] = r.ForecastUnits
	}
	var out []fastassortment.ItemUnits
	for _, item := range order {
		if forecast.HasRow(byItem[item], now, coverDays) {
			out = append(out, fastassortment.ItemUnits{CatalogItemID: item, Units: forecast.HorizonUnits(byItem[item], now, coverDays)})
		}
	}
	return out, nil
}

// supersedeFastPlan moves the node's previous plan to SUPERSEDED.
func (s *Service) supersedeFastPlan(ctx context.Context, nodeID string, now time.Time) error {
	previous, err := s.d.FastPlans.LatestOf(ctx, nodeID)
	if isNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if previous.State() == fastassortment.Superseded {
		return nil
	}
	if err := previous.Supersede(now); err != nil {
		return err
	}
	return s.d.FastPlans.Save(ctx, previous)
}

// GetFastAssortmentPlan returns the plan.
func (s *Service) GetFastAssortmentPlan(ctx context.Context, planID string) (views.FastAssortmentPlan, error) {
	p, err := s.d.FastPlans.Get(ctx, fastassortment.ID(planID))
	if err != nil {
		return views.FastAssortmentPlan{}, err
	}
	return fastPlanView(p), nil
}

// ListFastAssortmentPlans answers the keyset-paged plans of one node (every
// node when nodeID is empty), newest first.
func (s *Service) ListFastAssortmentPlans(ctx context.Context, nodeID string, afterCreatedAt time.Time, afterPlanID string, limit int) ([]views.FastAssortmentPlan, error) {
	plans, err := s.d.FastPlans.List(ctx, nodeID, afterCreatedAt, afterPlanID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]views.FastAssortmentPlan, len(plans))
	for i, p := range plans {
		out[i] = fastPlanView(p)
	}
	return out, nil
}

// FastAssortmentCoverage measures a plan over [from, to] from the demand lines
// of the node's region: the hit rate of the advised items and the share of the
// fillable orders the node received whole (ADR 0020).
func (s *Service) FastAssortmentCoverage(ctx context.Context, planID string, from, to time.Time) (views.FastAssortmentCoverage, error) {
	if !to.After(from) || to.Sub(from) > maxCoverageDays*24*time.Hour {
		return views.FastAssortmentCoverage{}, shared.Invalid("to must be after from, at most %d days", maxCoverageDays)
	}
	p, err := s.d.FastPlans.Get(ctx, fastassortment.ID(planID))
	if err != nil {
		return views.FastAssortmentCoverage{}, err
	}
	lines, err := s.d.Assortment.OrderLines(ctx, p.RegionID(), from.UTC(), to.UTC())
	if err != nil {
		return views.FastAssortmentCoverage{}, err
	}
	items := p.Items()
	advised := make([]string, len(items))
	for i, it := range items {
		advised[i] = it.CatalogItemID
	}
	c := fastassortment.Measure(advised, lines, p.NodeID(), p.RegionID())
	out := views.FastAssortmentCoverage{PlanID: planID, NodeID: p.NodeID(), From: from.UTC(), To: to.UTC(),
		AdvisedUnitsAtNode: c.AdvisedUnitsAtNode, AdvisedUnitsInRegion: c.AdvisedUnitsInRegion,
		OrdersWholeInPlan: c.OrdersWholeInPlan, OrdersWholeInPlanAtNode: c.OrdersWholeInPlanAtNode}
	if r, ok := c.HitRate(); ok {
		out.HitRate = &r
	}
	if r, ok := c.CompletedOrderShare(); ok {
		out.CompletedOrderShare = &r
	}
	return out, nil
}
