package usecases

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/application/views"
	"github.com/claudioed/seller-inbound/internal/domain/capacity"
	"github.com/claudioed/seller-inbound/internal/domain/inboundplan"
	"github.com/claudioed/seller-inbound/internal/domain/network"
	"github.com/claudioed/seller-inbound/internal/domain/placementoption"
	"github.com/claudioed/seller-inbound/internal/domain/placementplan"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// The generate half of the placement options of an inbound plan (ADR 0023):
// the CURRENT option, the best single vendor fulfilment centre and the
// optimized split, each judged against the placement advice of the plan's
// items. Nothing is stored here; the confirmation (placement_choice.go)
// recomputes the options before it acts.

// requirePlacementOptions answers not-found while the switch is off: the
// route family is dark (PLACEMENT_OPTIONS_ENABLED).
func (s *Service) requirePlacementOptions() error {
	if !s.cfg.PlacementOptionsEnabled {
		return ports.ErrNotFound
	}
	return nil
}

// draftPlan reads the plan and refuses anything but a DRAFT one.
func (s *Service) draftPlan(ctx context.Context, planID string) (*inboundplan.Plan, error) {
	p, err := s.d.Plans.Get(ctx, inboundplan.ID(planID))
	if err != nil {
		return nil, err
	}
	if p.State() != inboundplan.Draft {
		return nil, fmt.Errorf("%w: plan is %s, only a DRAFT plan has placement options", shared.ErrIllegalTransition, p.State())
	}
	return p, nil
}

// GetPlacementOptions answers the options of a DRAFT plan, best coverage first.
func (s *Service) GetPlacementOptions(ctx context.Context, planID string) (views.PlacementOptions, error) {
	if err := s.requirePlacementOptions(); err != nil {
		return views.PlacementOptions{}, err
	}
	p, err := s.draftPlan(ctx, planID)
	if err != nil {
		return views.PlacementOptions{}, err
	}
	opts, basis, err := s.placementOptionsOf(ctx, p)
	if err != nil {
		return views.PlacementOptions{}, err
	}
	out := views.PlacementOptions{PlanID: planID, Basis: basis, Options: make([]views.PlacementOption, len(opts))}
	for i, o := range opts {
		out.Options[i] = optionView(o)
	}
	return out, nil
}

func optionView(o placementoption.Option) views.PlacementOption {
	return views.PlacementOption{OptionID: o.ID, Kind: string(o.Kind), PlacementOption: o.Placement, DestinationNodeID: o.Destination,
		RecipientNodeIDs: o.Recipients, EffortBand: string(o.Band), ForecastCoverageBps: coveragePtr(o), CoveredRegions: o.Regions,
		CapacityEnforced: o.CapacityEnforced, Current: o.Current}
}

func coveragePtr(o placementoption.Option) *int {
	if !o.CoverageKnown {
		return nil
	}
	bps := o.CoverageBps
	return &bps
}

// placementOptionsOf computes the ordered options of a DRAFT plan and the
// basis of the advice they were judged against.
func (s *Service) placementOptionsOf(ctx context.Context, p *inboundplan.Plan) ([]placementoption.Option, string, error) {
	sn := p.Snapshot()
	now := s.d.Clock.Now()
	advice, basis, err := s.planAdvice(ctx, sn.Lines, now)
	if err != nil {
		return nil, "", err
	}
	current := optionOf(placementoption.KindCurrent, sn.DestinationID, currentPlaced(sn), sn.Lines, advice)
	current.Current, current.CapacityEnforced = true, sn.CapacityEnforced
	opts := []placementoption.Option{current}
	single, ok, err := s.bestSingleOption(ctx, sn, advice, now)
	if err != nil {
		return nil, "", err
	}
	if ok && placementoption.Better(single, current) {
		opts = append(opts, single)
	}
	split, ok, err := s.bestSplitOption(ctx, sn, advice, now)
	if err != nil {
		return nil, "", err
	}
	if ok {
		opts = append(opts, split)
	}
	placementoption.Order(opts)
	return opts, basis, nil
}

// planAdvice is the per-line placement advice (ADR 0012) for the default cover
// horizon, and the basis it came from: demand-forecast-v1 when any item used a
// forecast, else demand-heat-v1.
func (s *Service) planAdvice(ctx context.Context, lines []inboundplan.Line, now time.Time) ([][]placementoption.Suggestion, string, error) {
	asked, err := s.resolveBasis("")
	if err != nil {
		return nil, "", err
	}
	out := make([][]placementoption.Suggestion, len(lines))
	basis := placementplan.Basis
	for i, l := range lines {
		facts, err := s.readPlacementFacts(ctx, l.CatalogItemID, now)
		if err != nil {
			return nil, "", err
		}
		used, windowDays, heat, err := s.demandForBasis(ctx, asked, requests.ComputePlacementPlan{CatalogItemID: l.CatalogItemID, CoverDays: DefaultCoverDays}, facts.heat, now)
		if err != nil {
			return nil, "", err
		}
		if used == placementplan.BasisForecast {
			basis = used
		}
		for _, sg := range buildSuggestionsOver(heat, facts.nodes, facts.availability, DefaultCoverDays, windowDays) {
			out[i] = append(out[i], placementoption.Suggestion{NodeID: sg.NodeID, RegionID: sg.RegionID, Units: sg.SuggestedUnits})
		}
	}
	return out, basis, nil
}

// placed is where an option lands the plan's lines.
type placed struct {
	option         inboundplan.PlacementOption
	redistribution []inboundplan.RedistributionLine
	enforced       bool
}

func currentPlaced(sn inboundplan.Snapshot) placed {
	return placed{option: sn.PlacementOption, redistribution: sn.Redistribution, enforced: sn.CapacityEnforced}
}

// optionOf judges where a plan's lines land (the whole line at the destination,
// or the redistribution shares) against the advice.
func optionOf(kind placementoption.Kind, destination string, pl placed, lines []inboundplan.Line, advice [][]placementoption.Suggestion) placementoption.Option {
	items := make([]placementoption.Item, len(lines))
	nodes := map[string]bool{}
	for i, l := range lines {
		items[i] = placementoption.Item{Suggestions: advice[i], Allocated: map[string]int{}}
		if len(pl.redistribution) == 0 {
			items[i].Allocated[destination] = l.QtyEaches
			nodes[destination] = true
		}
	}
	for _, r := range pl.redistribution {
		items[r.LineNo-1].Allocated[r.NodeID] += r.QtyEaches
		nodes[r.NodeID] = true
	}
	recipients := make([]string, 0, len(nodes))
	for n := range nodes {
		recipients = append(recipients, n)
	}
	sort.Strings(recipients)
	bps, regions, known := placementoption.Coverage(items)
	return placementoption.Option{ID: placementoption.ID(kind, destination), Kind: kind, Placement: string(pl.option), Destination: destination,
		Recipients: recipients, Band: placementoption.BandFor(len(recipients)), CoverageBps: bps, CoverageKnown: known, Regions: regions,
		CapacityEnforced: pl.enforced}
}

// rehomeFacts are the ADR 0015 facts of the plan if it moved to node under
// option: the capacity gate (skipped at the node that already holds the plan's
// reservation) and, for NETWORK_SPLIT, the capacity-split-v1 redistribution.
func (s *Service) rehomeFacts(ctx context.Context, sn inboundplan.Snapshot, node network.Node, option inboundplan.PlacementOption, month string, now time.Time) (planFacts, error) {
	if err := node.CanReceive(); err != nil {
		return planFacts{}, err
	}
	facts := planFacts{placementOption: option, capacityEnforced: sn.CapacityEnforced}
	if node.ID != sn.DestinationID {
		var err error
		if facts.capacityEnforced, err = s.checkCapacity(ctx, sn.SellerID, node, volumeOf(sn.Lines), month, now); err != nil {
			return planFacts{}, err
		}
	}
	if option != inboundplan.NetworkSplit {
		return facts, nil
	}
	var err error
	facts.redistribution, facts.splitLimitKnown, facts.placementFeeBasis, err = s.networkSplitFacts(ctx, sn.SellerID, node, sn.Lines, month, now)
	return facts, err
}

// unfit is a candidate the plan cannot move to: no room, or no region to split in.
func unfit(err error) bool {
	return errors.Is(err, capacity.ErrInboundCapacityExceeded) || errors.Is(err, capacity.ErrNetworkSplitUnavailable) ||
		errors.Is(err, network.ErrNodeCannotReceive)
}

// bestSingleOption is the vendor fulfilment centre with the best coverage that
// can receive the plan's volume.
func (s *Service) bestSingleOption(ctx context.Context, sn inboundplan.Snapshot, advice [][]placementoption.Suggestion, now time.Time) (placementoption.Option, bool, error) {
	fcs, err := s.d.Nodes.VendorFulfillmentCenters(ctx)
	if err != nil {
		return placementoption.Option{}, false, err
	}
	month := shared.MonthOf(sn.CreatedAt)
	var cands []placementoption.Option
	for _, fc := range fcs {
		if fc.ID == sn.DestinationID {
			continue
		}
		facts, err := s.rehomeFacts(ctx, sn, fc, inboundplan.SellerSplit, month, now)
		if unfit(err) {
			continue
		}
		if err != nil {
			return placementoption.Option{}, false, err
		}
		cands = append(cands, optionOf(placementoption.KindBestSingle, fc.ID, placed{option: inboundplan.SellerSplit, enforced: facts.capacityEnforced}, sn.Lines, advice))
	}
	best, ok := placementoption.Best(cands)
	return best, ok, nil
}

// bestSplitOption is the inbound cross-dock whose capacity-split-v1
// redistribution has the best coverage. The plan's own current split is not
// offered again.
func (s *Service) bestSplitOption(ctx context.Context, sn inboundplan.Snapshot, advice [][]placementoption.Suggestion, now time.Time) (placementoption.Option, bool, error) {
	docks, err := s.d.Nodes.ActiveCrossDocks(ctx)
	if err != nil {
		return placementoption.Option{}, false, err
	}
	month := shared.MonthOf(sn.CreatedAt)
	var cands []placementoption.Option
	for _, cd := range docks {
		if sn.PlacementOption == inboundplan.NetworkSplit && cd.ID == sn.DestinationID {
			continue
		}
		facts, err := s.rehomeFacts(ctx, sn, cd, inboundplan.NetworkSplit, month, now)
		if unfit(err) {
			continue
		}
		if err != nil {
			return placementoption.Option{}, false, err
		}
		cands = append(cands, optionOf(placementoption.KindOptimizedSplit, cd.ID,
			placed{option: inboundplan.NetworkSplit, redistribution: facts.redistribution, enforced: facts.capacityEnforced}, sn.Lines, advice))
	}
	best, ok := placementoption.Best(cands)
	return best, ok, nil
}
