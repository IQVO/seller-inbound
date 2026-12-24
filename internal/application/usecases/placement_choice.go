package usecases

import (
	"context"
	"sort"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/application/views"
	"github.com/claudioed/seller-inbound/internal/domain/inboundplan"
	"github.com/claudioed/seller-inbound/internal/domain/placementoption"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// ChoosePlacement is the placement confirmation of ADR 0023. It recomputes the
// options, refuses an id no longer offered (placement-option-stale) and, for an
// option other than the plan's current one, re-homes the DRAFT plan: the new
// destination and facts, the reservation moved from the old destination to the
// new one in the plan's creation month, and the capacity re-checked, all in one
// unit of work. It raises InboundPlacementConfirmed and does NOT confirm the plan.
func (s *Service) ChoosePlacement(ctx context.Context, in requests.ChoosePlacement) (views.PlacementChoice, error) {
	if err := s.requirePlacementOptions(); err != nil {
		return views.PlacementChoice{}, err
	}
	kind, node, ok := placementoption.ParseID(in.OptionID)
	if !ok {
		return views.PlacementChoice{}, shared.Invalid("optionId %q is not a placement option id", in.OptionID)
	}
	var out views.PlacementChoice
	err := s.atomically(ctx, func(ctx context.Context) error {
		p, err := s.draftPlan(ctx, in.PlanID)
		if err != nil {
			return err
		}
		if err := s.requireActiveSeller(ctx, p.SellerID()); err != nil {
			return err
		}
		opts, basis, err := s.placementOptionsOf(ctx, p)
		if err != nil {
			return err
		}
		chosen, found := findOption(opts, in.OptionID)
		if !found {
			return ports.ErrPlacementOptionStale
		}
		now := s.d.Clock.Now()
		if !chosen.Current {
			if err := s.rehome(ctx, p, kind, node, now); err != nil {
				return err
			}
		}
		ev := choiceEvent(p, chosen, opts, basis, !chosen.Current, now)
		if err := s.d.Outbox.Append(ctx, ev); err != nil {
			return err
		}
		out = views.PlacementChoice{PlanID: in.PlanID, OptionID: chosen.ID, Kind: string(chosen.Kind), EffortBand: string(chosen.Band),
			Rehomed: !chosen.Current, Plan: planView(p)}
		return nil
	})
	return out, err
}

func findOption(opts []placementoption.Option, id string) (placementoption.Option, bool) {
	for _, o := range opts {
		if o.ID == id {
			return o, true
		}
	}
	return placementoption.Option{}, false
}

// rehome moves the DRAFT plan to the node the option names.
func (s *Service) rehome(ctx context.Context, p *inboundplan.Plan, kind placementoption.Kind, nodeID string, now time.Time) error {
	node, err := s.requireNode(ctx, nodeID)
	if err != nil {
		return err
	}
	option := inboundplan.SellerSplit
	if kind == placementoption.KindOptimizedSplit {
		option = inboundplan.NetworkSplit
	}
	sn := p.Snapshot()
	month := shared.MonthOf(sn.CreatedAt)
	facts, err := s.rehomeFacts(ctx, sn, node, option, month, now)
	if err != nil {
		return err
	}
	if err := s.d.Capacity.Release(ctx, sn.SellerID, month, sn.DestinationID, p.VolumeDm3()); err != nil {
		return err
	}
	if err := p.ChoosePlacement(inboundplan.Placement{DestinationID: nodeID, Option: option, Redistribution: facts.redistribution,
		SplitLimitKnown: facts.splitLimitKnown, FeeBasis: facts.placementFeeBasis, CapacityEnforced: facts.capacityEnforced}); err != nil {
		return err
	}
	if err := s.d.Plans.Save(ctx, p); err != nil {
		return err
	}
	return s.d.Capacity.Reserve(ctx, sn.SellerID, month, nodeID, p.VolumeDm3(), now)
}

func choiceEvent(p *inboundplan.Plan, chosen placementoption.Option, opts []placementoption.Option, basis string, rehomed bool, at time.Time) inboundplan.InboundPlacementConfirmed {
	return inboundplan.InboundPlacementConfirmed{Header: shared.Header{Version: p.Version(), At: at.UTC()}, PlanID: p.ID(), SellerID: p.SellerID(),
		OptionID: chosen.ID, Kind: string(chosen.Kind), EffortBand: string(chosen.Band), CoverageBps: coveragePtr(chosen),
		OfferedKinds: offeredKinds(opts), Basis: basis, Rehomed: rehomed}
}

func offeredKinds(opts []placementoption.Option) []string {
	seen := map[string]bool{}
	var out []string
	for _, o := range opts {
		if !seen[string(o.Kind)] {
			seen[string(o.Kind)] = true
			out = append(out, string(o.Kind))
		}
	}
	sort.Strings(out)
	return out
}
