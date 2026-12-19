package inboundplan_test

import (
	"errors"
	"reflect"
	"sort"
	"strconv"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/seller-inbound/internal/domain/inboundplan"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
	"github.com/claudioed/seller-inbound/internal/domain/shared/gs1"
)

// planZone is a non-UTC zone: every instant the plan keeps must come back in UTC.
var planZone = time.FixedZone("UTC-3", -3*60*60)

var planNodes = []string{"node-a", "node-b", "node-c"}

// planModel is the oracle of one InboundPlan: the lines (fixed at Create), the chosen
// placement facts, the state, the version and the instants.
type planModel struct {
	p   *inboundplan.Plan
	cov *modelCoverage
	now time.Time

	lines       []inboundplan.Line
	packing     inboundplan.PackingOption
	destination string
	option      inboundplan.PlacementOption
	redist      []inboundplan.RedistributionLine
	limitKnown  bool
	fee         *inboundplan.FeeBasis
	enforced    bool
	state       inboundplan.State
	createdAt   time.Time
	confirmedAt time.Time
	cancelledAt time.Time
	version     int64
}

func planGTIN(t *rapid.T, i int) string {
	g, err := gs1.NewGTIN("061414100001" + strconv.Itoa(i))
	if err != nil {
		t.Fatalf("gtin %d: %v", i, err)
	}
	return g.String()
}

// volume is the documented plan volume: the sum of qty x unit volume, or 0 (unknown) as soon
// as one line has no declared unit volume.
func (m *planModel) volume() int64 {
	var v int64
	for _, l := range m.lines {
		if l.UnitVolumeDm3 == 0 {
			return 0
		}
		v += int64(l.QtyEaches) * int64(l.UnitVolumeDm3)
	}
	return v
}

func (m *planModel) tick(t *rapid.T) time.Time {
	m.now = m.now.Add(time.Duration(rapid.IntRange(0, 7200).Draw(t, "seconds")) * time.Second)
	return m.now
}

// drawNetworkSplit spreads every line over one or two nodes (a two-node line splits at a
// drawn point, 1 each at the edges) and names the nodes, sorted, in the fee basis.
func (m *planModel) drawNetworkSplit(t *rapid.T) ([]inboundplan.RedistributionLine, *inboundplan.FeeBasis) {
	var redist []inboundplan.RedistributionLine
	used := map[string]bool{}
	for i, l := range m.lines {
		first := rapid.SampledFrom(planNodes).Draw(t, "node")
		used[first] = true
		if l.QtyEaches < 2 || rapid.Bool().Draw(t, "whole") {
			redist = append(redist, inboundplan.RedistributionLine{NodeID: first, LineNo: i + 1, QtyEaches: l.QtyEaches})
			continue
		}
		second := planNodes[(slicesIndex(planNodes, first)+1)%len(planNodes)]
		used[second] = true
		cut := rapid.IntRange(1, l.QtyEaches-1).Draw(t, "cut")
		redist = append(redist, inboundplan.RedistributionLine{NodeID: first, LineNo: i + 1, QtyEaches: cut},
			inboundplan.RedistributionLine{NodeID: second, LineNo: i + 1, QtyEaches: l.QtyEaches - cut})
	}
	var nodes []string
	for n := range used {
		nodes = append(nodes, n)
	}
	sort.Strings(nodes)
	return redist, &inboundplan.FeeBasis{Basis: string(inboundplan.NetworkSplit), Month: "2026-07", Dm3: m.volume(), NodeIDs: nodes}
}

func slicesIndex(s []string, v string) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}

// planBreakers each break one ADR 0015 rule of a placement; a DRAFT plan refuses it.
var planBreakers = []string{"destination", "option", "no-redistribution", "short-line", "over-line", "zero-share", "unknown-line",
	"dup-share", "no-fee", "fee-basis", "fee-month", "fee-dm3", "fee-nodes", "seller-with-fee"}

func (m *planModel) breakPlacement(t *rapid.T, pl *inboundplan.Placement) string {
	how := rapid.SampledFrom(planBreakers).Draw(t, "break")
	first := &pl.Redistribution[0]
	switch how {
	case "destination":
		pl.DestinationID = "-node"
	case "option":
		pl.Option = ""
	case "no-redistribution":
		pl.Redistribution = nil
	case "short-line":
		first.QtyEaches--
	case "over-line":
		first.QtyEaches++
	case "zero-share":
		pl.Redistribution = append(pl.Redistribution, inboundplan.RedistributionLine{NodeID: "node-z", LineNo: 1, QtyEaches: 0})
	case "unknown-line":
		first.LineNo = len(m.lines) + 1
	case "dup-share":
		pl.Redistribution = append(pl.Redistribution, *first)
	case "no-fee":
		pl.FeeBasis = nil
	case "fee-basis":
		pl.FeeBasis.Basis = string(inboundplan.SellerSplit)
	case "fee-month":
		pl.FeeBasis.Month = "2026-13"
	case "fee-dm3":
		pl.FeeBasis.Dm3++
	case "fee-nodes":
		pl.FeeBasis.NodeIDs = append(pl.FeeBasis.NodeIDs, "node-z")
	case "seller-with-fee":
		pl.Option, pl.Redistribution = inboundplan.SellerSplit, nil
	}
	return how
}

func (m *planModel) choosePlacement(t *rapid.T) {
	kind := rapid.SampledFrom([]string{"seller", "network", "broken"}).Draw(t, "placement")
	pl := inboundplan.Placement{DestinationID: rapid.SampledFrom(planNodes).Draw(t, "destination"), Option: inboundplan.SellerSplit,
		SplitLimitKnown: rapid.Bool().Draw(t, "limitKnown"), CapacityEnforced: rapid.Bool().Draw(t, "enforced")}
	if kind != "seller" {
		pl.Option = inboundplan.NetworkSplit
		pl.Redistribution, pl.FeeBasis = m.drawNetworkSplit(t)
	}
	if kind == "broken" {
		kind += "-" + m.breakPlacement(t, &pl)
	}
	before := m.p.Snapshot()
	err := m.p.ChoosePlacement(pl)
	switch {
	case m.state != inboundplan.Draft:
		m.cov.hit("choose-illegal")
		m.refused(t, "ChoosePlacement", before, err, shared.ErrIllegalTransition)
	case kind != "seller" && kind != "network":
		m.cov.hit("choose-refused")
		m.refused(t, "ChoosePlacement "+kind, before, err, shared.ErrValidation)
	default:
		m.cov.hit("choose-" + kind)
		if err != nil {
			t.Fatalf("ChoosePlacement(%s %+v): %v", kind, pl, err)
		}
		m.destination, m.option, m.limitKnown, m.enforced = pl.DestinationID, pl.Option, pl.SplitLimitKnown, pl.CapacityEnforced
		m.redist, m.fee = pl.Redistribution, pl.FeeBasis
		m.version++
		// the plan owns copies: changing the caller's slices afterwards changes nothing
		if len(pl.Redistribution) > 0 {
			m.redist = append([]inboundplan.RedistributionLine(nil), pl.Redistribution...)
			fee := *pl.FeeBasis
			fee.NodeIDs = append([]string(nil), pl.FeeBasis.NodeIDs...)
			m.fee = &fee
			pl.Redistribution[0].QtyEaches = -7
			pl.FeeBasis.NodeIDs[0] = "mutated"
		}
	}
}

func (m *planModel) refused(t *rapid.T, what string, before inboundplan.Snapshot, err, want error) {
	if !errors.Is(err, want) {
		t.Fatalf("%s on a %s plan: %v, want %v", what, m.state, err, want)
	}
	if after := m.p.Snapshot(); !reflect.DeepEqual(before, after) {
		t.Fatalf("a refused %s changed the plan\nbefore %+v\nafter  %+v", what, before, after)
	}
}

func (m *planModel) confirm(t *rapid.T) {
	before, now := m.p.Snapshot(), m.tick(t)
	evs, err := m.p.Confirm(now)
	if m.state != inboundplan.Draft {
		m.cov.hit("confirm-illegal")
		if len(evs) != 0 {
			t.Fatalf("a refused Confirm raised %v", evs)
		}
		m.refused(t, "Confirm", before, err, shared.ErrIllegalTransition)
		return
	}
	m.cov.hit("confirm")
	if err != nil || len(evs) != 1 {
		t.Fatalf("Confirm a DRAFT plan: %v %v", evs, err)
	}
	m.state, m.confirmedAt, m.version = inboundplan.Confirmed, now.UTC(), m.version+1
	want := inboundplan.InboundPlanConfirmed{Header: shared.Header{Version: m.version, At: now.UTC()}, PlanID: "pln-1", SellerID: "seller-1",
		DestinationNodeID: m.destination, Packing: m.packing, Lines: m.lines, PlacementOption: m.option,
		Redistribution: m.redistOrNil(), PlacementFeeBasis: m.fee}
	if e := evs[0]; e.EventName() != "InboundPlanConfirmed" || e.Entity() != inboundplan.Entity || e.SubjectID() != "pln-1" || !reflect.DeepEqual(e, want) {
		t.Fatalf("Confirm event %+v\nwant          %+v", evs[0], want)
	}
}

func (m *planModel) redistOrNil() []inboundplan.RedistributionLine {
	if len(m.redist) == 0 {
		return nil
	}
	return m.redist
}

func (m *planModel) cancel(t *rapid.T) {
	before, now := m.p.Snapshot(), m.tick(t)
	err := m.p.Cancel(now)
	if m.state != inboundplan.Draft {
		m.cov.hit("cancel-illegal")
		m.refused(t, "Cancel", before, err, shared.ErrIllegalTransition)
		return
	}
	m.cov.hit("cancel")
	if err != nil {
		t.Fatalf("Cancel a DRAFT plan: %v", err)
	}
	m.state, m.cancelledAt, m.version = inboundplan.Cancelled, now.UTC(), m.version+1
}

func (m *planModel) ensureConfirmed(t *rapid.T) {
	before := m.p.Snapshot()
	err := m.p.EnsureConfirmed()
	if m.state == inboundplan.Confirmed {
		if err != nil {
			t.Fatalf("EnsureConfirmed on a CONFIRMED plan: %v", err)
		}
	} else if !errors.Is(err, shared.ErrIllegalTransition) {
		t.Fatalf("EnsureConfirmed on a %s plan: %v, want ErrIllegalTransition", m.state, err)
	}
	if after := m.p.Snapshot(); !reflect.DeepEqual(before, after) {
		t.Fatalf("EnsureConfirmed changed the plan")
	}
}

// createInvalid: Create refuses lines that break one documented bound.
func (m *planModel) createInvalid(t *rapid.T) {
	line := inboundplan.Line{CatalogItemID: "item-9", GTIN: planGTIN(t, 9), QtyEaches: 1}
	bad := map[string]func(*inboundplan.NewPlan){
		"no-lines":  func(n *inboundplan.NewPlan) { n.Lines = nil },
		"dup-item":  func(n *inboundplan.NewPlan) { n.Lines = append(n.Lines, line) },
		"qty-0":     func(n *inboundplan.NewPlan) { n.Lines[0].QtyEaches = 0 },
		"qty-max+1": func(n *inboundplan.NewPlan) { n.Lines[0].QtyEaches = inboundplan.MaxQtyEaches + 1 },
		"vol-neg":   func(n *inboundplan.NewPlan) { n.Lines[0].UnitVolumeDm3 = -1 },
		"vol-max+1": func(n *inboundplan.NewPlan) { n.Lines[0].UnitVolumeDm3 = inboundplan.MaxUnitVolumeDm3 + 1 },
		"gtin-check": func(n *inboundplan.NewPlan) {
			g := n.Lines[0].GTIN
			n.Lines[0].GTIN = g[:13] + string('0'+(g[13]-'0'+1)%10)
		},
		"packing": func(n *inboundplan.NewPlan) { n.Packing = "LOOSE" },
		"seller":  func(n *inboundplan.NewPlan) { n.SellerID = "seller:1" },
		"dest":    func(n *inboundplan.NewPlan) { n.DestinationID = "" },
		"item":    func(n *inboundplan.NewPlan) { n.Lines[0].CatalogItemID = "item 9" },
	}
	names := []string{"no-lines", "dup-item", "qty-0", "qty-max+1", "vol-neg", "vol-max+1", "gtin-check", "packing", "seller", "dest", "item"}
	name := rapid.SampledFrom(names).Draw(t, "broken")
	in := inboundplan.NewPlan{ID: "pln-2", SellerID: "seller-1", DestinationID: "node-a", Packing: inboundplan.Individual, Lines: []inboundplan.Line{line}}
	bad[name](&in)
	if p, err := inboundplan.Create(in, m.now); !errors.Is(err, shared.ErrValidation) || p != nil {
		t.Fatalf("Create with a broken %s = %v %v, want ErrValidation", name, p, err)
	}
}

// check: the plan reads exactly as the model, and its persisted form restores unchanged.
func (m *planModel) check(t *rapid.T) {
	p := m.p
	want := inboundplan.Snapshot{ID: "pln-1", SellerID: "seller-1", DestinationID: m.destination, Packing: m.packing, Lines: m.lines,
		PlacementOption: m.option, Redistribution: m.redistOrNil(), SplitLimitKnown: m.limitKnown, PlacementFeeBasis: m.fee,
		CapacityEnforced: m.enforced, State: m.state, CreatedAt: m.createdAt, ConfirmedAt: m.confirmedAt, CancelledAt: m.cancelledAt, Version: m.version}
	snap := p.Snapshot()
	if !reflect.DeepEqual(snap, want) {
		t.Fatalf("snapshot %+v\nmodel    %+v", snap, want)
	}
	planned := map[string]int{}
	for _, l := range m.lines {
		planned[l.CatalogItemID] = l.QtyEaches
	}
	if p.State() != m.state || p.Version() != m.version || p.VolumeDm3() != m.volume() || p.DestinationNodeID() != m.destination ||
		p.PlacementOption() != m.option || p.SplitLimitKnown() != m.limitKnown || p.CapacityEnforced() != m.enforced ||
		!reflect.DeepEqual(p.PlannedByItem(), planned) || !reflect.DeepEqual(p.PlacementFeeBasis(), m.fee) {
		t.Fatalf("getters disagree with the model %+v (volume %d)", want, m.volume())
	}
	back, err := inboundplan.Restore(snap)
	if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
		t.Fatalf("Restore(Snapshot()) in %s: %v", m.state, err)
	}
}

func drawPlanLines(t *rapid.T) []inboundplan.Line {
	var lines []inboundplan.Line
	for i := range rapid.IntRange(1, 3).Draw(t, "lines") {
		lines = append(lines, inboundplan.Line{CatalogItemID: "item-" + strconv.Itoa(i), GTIN: planGTIN(t, i),
			QtyEaches:     rapid.SampledFrom([]int{1, 2, 7, 40}).Draw(t, "qty"),
			UnitVolumeDm3: rapid.SampledFrom([]int{0, 1, 3, inboundplan.MaxUnitVolumeDm3}).Draw(t, "unitVolume")})
	}
	return lines
}

func runPlanModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		now := time.Date(2026, 7, 1, 9, 0, 0, 0, planZone)
		m := &planModel{cov: cov, now: now, lines: drawPlanLines(t), state: inboundplan.Draft, version: 1, createdAt: now.UTC(),
			packing:     rapid.SampledFrom([]inboundplan.PackingOption{inboundplan.Individual, inboundplan.CasePacked}).Draw(t, "packing"),
			destination: "node-a", option: inboundplan.SellerSplit}
		in := inboundplan.NewPlan{ID: "pln-1", SellerID: "seller-1", DestinationID: m.destination, Packing: m.packing, Lines: m.lines}
		switch rapid.SampledFrom([]string{"default", "seller", "network"}).Draw(t, "initial") {
		case "seller": // "default" leaves the option empty: Create defaults it to SELLER_SPLIT
			in.PlacementOption = inboundplan.SellerSplit
		case "network":
			m.option = inboundplan.NetworkSplit
			m.redist, m.fee = m.drawNetworkSplit(t)
			in.PlacementOption, in.Redistribution, in.PlacementFeeBasis = m.option, m.redist, m.fee
		}
		p, err := inboundplan.Create(in, now)
		if err != nil {
			t.Fatalf("Create(%+v): %v", in, err)
		}
		m.p = p
		cov.repeat(t, map[string]func(*rapid.T){
			"choosePlacement": m.choosePlacement, "choosePlacementAgain": m.choosePlacement, "confirm": m.confirm, "cancel": m.cancel,
			"ensureConfirmed": m.ensureConfirmed, "createInvalid": m.createInvalid,
		}, m.check, func() string { return string(m.state) })
	})
}

// TestInboundPlanModelProp: random ChoosePlacement (seller split, network split, or one
// ADR 0015 rule broken) / Confirm / Cancel / EnsureConfirmed sequences keep the plan equal to
// its model: a DRAFT plan refuses a broken placement with ErrValidation, every command on a
// CONFIRMED or CANCELLED plan is ErrIllegalTransition, refused commands change nothing, an
// accepted one adds one version, Confirm raises one InboundPlanConfirmed carrying exactly the
// chosen placement, and every reachable state restores from its snapshot.
func TestInboundPlanModelProp(t *testing.T) { runPlanModel(t, nil) }

// TestInboundPlanModelPropCoverage: the generator reaches CONFIRMED and CANCELLED and every
// outcome of every command.
func TestInboundPlanModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runPlanModel(t, cov)
	cov.require(t, []string{string(inboundplan.Confirmed), string(inboundplan.Cancelled)},
		"choose-seller", "choose-network", "choose-refused", "choose-illegal", "confirm", "confirm-illegal", "cancel", "cancel-illegal")
}
