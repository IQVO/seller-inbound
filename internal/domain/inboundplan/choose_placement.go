package inboundplan

import (
	"fmt"

	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// Placement is where a DRAFT plan lands after the seller chose a placement
// option (ADR 0023): the destination, the option and the ADR 0015 facts that
// go with it.
type Placement struct {
	DestinationID    string
	Option           PlacementOption
	Redistribution   []RedistributionLine
	SplitLimitKnown  bool
	FeeBasis         *FeeBasis
	CapacityEnforced bool
}

// ChoosePlacement re-homes a DRAFT plan: destination, option and the placement
// facts are replaced together, the version moves by one. The result must pass
// the invariants of a created plan (checkValues); a refused choice changes
// nothing. It does not confirm the plan.
func (p *Plan) ChoosePlacement(pl Placement) error {
	if p.state != Draft {
		return fmt.Errorf("%w: plan is %s, only a DRAFT plan can choose a placement", shared.ErrIllegalTransition, p.state)
	}
	next := p.Snapshot()
	next.DestinationID, next.PlacementOption = pl.DestinationID, pl.Option
	next.Redistribution = append([]RedistributionLine(nil), pl.Redistribution...)
	next.SplitLimitKnown, next.PlacementFeeBasis = pl.SplitLimitKnown, copyFeeBasis(pl.FeeBasis)
	next.CapacityEnforced = pl.CapacityEnforced
	if len(pl.Redistribution) == 0 {
		next.Redistribution = nil
	}
	if err := checkValues(next); err != nil {
		return shared.Invalid("%v", err)
	}
	p.destination, p.placementOption = next.DestinationID, next.PlacementOption
	p.redistribution, p.splitLimitKnown = next.Redistribution, next.SplitLimitKnown
	p.placementFeeBasis, p.capacityEnforced = next.PlacementFeeBasis, next.CapacityEnforced
	p.version++
	return nil
}
