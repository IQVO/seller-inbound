package inboundplan

import (
	"errors"
	"testing"

	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

var splitTo = Placement{
	DestinationID: "node-2", Option: NetworkSplit,
	Redistribution:  []RedistributionLine{{NodeID: "fc-a", LineNo: 1, QtyEaches: 40}, {NodeID: "fc-b", LineNo: 1, QtyEaches: 20}},
	SplitLimitKnown: true, FeeBasis: &FeeBasis{Basis: "NETWORK_SPLIT", Month: "2026-10", Dm3: 120, NodeIDs: []string{"fc-a", "fc-b"}},
	CapacityEnforced: true,
}

func draftWithVolume(t *testing.T) *Plan {
	t.Helper()
	p, err := newPlan(t, func(in *NewPlan) { in.Lines = in.Lines[:1]; in.Lines[0].QtyEaches = 60; in.Lines[0].UnitVolumeDm3 = 2 })
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestChoosePlacementRehomesADraftPlan(t *testing.T) {
	p := draftWithVolume(t)
	before := p.Version()
	if err := p.ChoosePlacement(splitTo); err != nil {
		t.Fatalf("choose: %v", err)
	}
	sn := p.Snapshot()
	if sn.DestinationID != "node-2" || sn.PlacementOption != NetworkSplit || len(sn.Redistribution) != 2 ||
		!sn.SplitLimitKnown || !sn.CapacityEnforced || sn.PlacementFeeBasis == nil || sn.Version != before+1 || sn.State != Draft {
		t.Fatalf("snapshot = %+v", sn)
	}
}

func TestChoosePlacementBackToASingleDestinationDropsTheSplitFacts(t *testing.T) {
	p := draftWithVolume(t)
	if err := p.ChoosePlacement(splitTo); err != nil {
		t.Fatal(err)
	}
	if err := p.ChoosePlacement(Placement{DestinationID: "fc-c", Option: SellerSplit}); err != nil {
		t.Fatalf("choose: %v", err)
	}
	sn := p.Snapshot()
	if sn.DestinationID != "fc-c" || sn.PlacementOption != SellerSplit || sn.Redistribution != nil || sn.PlacementFeeBasis != nil ||
		sn.SplitLimitKnown || sn.Version != 3 {
		t.Fatalf("snapshot = %+v", sn)
	}
}

func TestChoosePlacementNeedsADraftPlan(t *testing.T) {
	for name, move := range map[string]func(*Plan) error{
		"confirmed": func(p *Plan) error { _, err := p.Confirm(t0); return err },
		"cancelled": func(p *Plan) error { return p.Cancel(t0) },
	} {
		p := draftWithVolume(t)
		if err := move(p); err != nil {
			t.Fatal(err)
		}
		if err := p.ChoosePlacement(splitTo); !errors.Is(err, shared.ErrIllegalTransition) {
			t.Errorf("%s: err = %v, want illegal transition", name, err)
		}
	}
}

func TestChoosePlacementRechecksTheADR0015Invariants(t *testing.T) {
	bad := map[string]Placement{
		"split without redistribution": {DestinationID: "node-2", Option: NetworkSplit, FeeBasis: splitTo.FeeBasis},
		"single with redistribution":   {DestinationID: "node-2", Option: SellerSplit, Redistribution: splitTo.Redistribution},
		"redistribution not covering":  {DestinationID: "node-2", Option: NetworkSplit, Redistribution: splitTo.Redistribution[:1], FeeBasis: splitTo.FeeBasis},
		"unknown option":               {DestinationID: "node-2", Option: "X"},
		"bad destination":              {DestinationID: "", Option: SellerSplit},
	}
	for name, pl := range bad {
		p := draftWithVolume(t)
		want := p.Snapshot()
		if err := p.ChoosePlacement(pl); !errors.Is(err, shared.ErrValidation) {
			t.Errorf("%s: err = %v, want validation", name, err)
		}
		if got := p.Snapshot(); got.Version != want.Version || got.DestinationID != want.DestinationID {
			t.Errorf("%s: a refused choice changed the plan: %+v", name, got)
		}
	}
}

func TestChoosePlacementCopiesItsInputs(t *testing.T) {
	p := draftWithVolume(t)
	pl := splitTo
	pl.Redistribution = append([]RedistributionLine(nil), splitTo.Redistribution...)
	if err := p.ChoosePlacement(pl); err != nil {
		t.Fatal(err)
	}
	pl.Redistribution[0].NodeID = "zzz"
	if p.Redistribution()[0].NodeID != "fc-a" {
		t.Fatal("the plan shares the caller's slice")
	}
}
