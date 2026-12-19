package placementplan_test

import (
	"errors"
	"reflect"
	"strconv"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/seller-inbound/internal/domain/placementplan"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// placementZone is a non-UTC zone: every instant the plan keeps must come back in UTC.
var placementZone = time.FixedZone("UTC-4", -4*60*60)

// placementModel is the oracle of one PlacementPlan: the computed values (fixed at
// Compute), the state, the version and the acceptance and supersession instants.
type placementModel struct {
	p   *placementplan.Plan
	cov *modelCoverage
	now time.Time

	in           placementplan.NewPlan
	basis        string
	state        placementplan.State
	acceptedAt   time.Time
	supersededAt time.Time
	version      int64
	createdAt    time.Time
}

func (m *placementModel) tick(t *rapid.T) time.Time {
	m.now = m.now.Add(time.Duration(rapid.IntRange(0, 7200).Draw(t, "seconds")) * time.Second)
	return m.now
}

// refused: the command answers ErrIllegalTransition and leaves the plan as it was.
func (m *placementModel) refused(t *rapid.T, what string, before placementplan.Snapshot, err error) {
	if !errors.Is(err, shared.ErrIllegalTransition) {
		t.Fatalf("%s on a %s plan: %v, want ErrIllegalTransition", what, m.state, err)
	}
	if after := m.p.Snapshot(); !reflect.DeepEqual(before, after) {
		t.Fatalf("a refused %s changed the plan\nbefore %+v\nafter  %+v", what, before, after)
	}
}

func (m *placementModel) accept(t *rapid.T) {
	before, now := m.p.Snapshot(), m.tick(t)
	err := m.p.Accept(now)
	if m.state != placementplan.Suggested {
		m.cov.hit("accept-refused")
		m.refused(t, "Accept", before, err)
		return
	}
	m.cov.hit("accept")
	if err != nil {
		t.Fatalf("Accept a SUGGESTED plan: %v", err)
	}
	m.state, m.acceptedAt, m.version = placementplan.Accepted, now.UTC(), m.version+1
}

func (m *placementModel) supersede(t *rapid.T) {
	before, now := m.p.Snapshot(), m.tick(t)
	err := m.p.Supersede(now)
	if m.state == placementplan.Superseded {
		m.cov.hit("supersede-refused")
		m.refused(t, "Supersede", before, err)
		return
	}
	m.cov.hit("supersede-" + string(m.state))
	if err != nil {
		t.Fatalf("Supersede a %s plan: %v", m.state, err)
	}
	m.state, m.supersededAt, m.version = placementplan.Superseded, now.UTC(), m.version+1
}

// computeInvalid: Compute refuses an input past one documented bound with ErrValidation and
// returns neither a plan nor an event.
func (m *placementModel) computeInvalid(t *rapid.T) {
	ok := placementplan.NewPlan{ID: "pp-2", SellerID: "seller-1", CatalogItemID: "item-1", CoverDays: 1, WindowDays: 1}
	sug := placementSuggestion(0, 1)
	bad := map[string]func(*placementplan.NewPlan){
		"id":       func(n *placementplan.NewPlan) { n.ID = "" },
		"seller":   func(n *placementplan.NewPlan) { n.SellerID = "seller:1" },
		"item":     func(n *placementplan.NewPlan) { n.CatalogItemID = "item 1" },
		"cover-0":  func(n *placementplan.NewPlan) { n.CoverDays = placementplan.MinCoverDays - 1 },
		"cover-91": func(n *placementplan.NewPlan) { n.CoverDays = placementplan.MaxCoverDays + 1 },
		"window-0": func(n *placementplan.NewPlan) { n.WindowDays = 0 },
		"units-0": func(n *placementplan.NewPlan) {
			s := sug
			s.SuggestedUnits = 0
			n.Suggestions = append(n.Suggestions, s)
		},
		"demand-0": func(n *placementplan.NewPlan) {
			s := sug
			s.Evidence.RegionDemandUnits = 0
			n.Suggestions = append(n.Suggestions, s)
		},
		"avail-neg": func(n *placementplan.NewPlan) {
			s := sug
			s.Evidence.NodeAvailabilityUnits = -1
			n.Suggestions = append(n.Suggestions, s)
		},
		"ev-cover-91": func(n *placementplan.NewPlan) {
			s := sug
			s.Evidence.CoverDays = 91
			n.Suggestions = append(n.Suggestions, s)
		},
		"dup-node":      func(n *placementplan.NewPlan) { n.Suggestions = append(n.Suggestions, sug, sug) },
		"node-invalid":  func(n *placementplan.NewPlan) { s := sug; s.NodeID = "-n"; n.Suggestions = append(n.Suggestions, s) },
		"region-invald": func(n *placementplan.NewPlan) { s := sug; s.RegionID = ""; n.Suggestions = append(n.Suggestions, s) },
	}
	names := []string{"id", "seller", "item", "cover-0", "cover-91", "window-0", "units-0", "demand-0", "avail-neg", "ev-cover-91", "dup-node", "node-invalid", "region-invald"}
	name := rapid.SampledFrom(names).Draw(t, "broken")
	in := ok
	bad[name](&in)
	p, evs, err := placementplan.Compute(in, m.now)
	if !errors.Is(err, shared.ErrValidation) || p != nil || len(evs) != 0 {
		t.Fatalf("Compute with a broken %s = %v %v %v, want ErrValidation and nothing else", name, p, evs, err)
	}
}

func (m *placementModel) check(t *rapid.T) {
	p := m.p
	want := placementplan.Snapshot{ID: m.in.ID, SellerID: m.in.SellerID, CatalogItemID: m.in.CatalogItemID,
		CoverDays: m.in.CoverDays, WindowDays: m.in.WindowDays, Basis: m.basis, Suggestions: m.in.Suggestions,
		State: m.state, CreatedAt: m.createdAt, AcceptedAt: m.acceptedAt, SupersededAt: m.supersededAt, Version: m.version}
	snap := p.Snapshot()
	if !reflect.DeepEqual(snap, want) {
		t.Fatalf("snapshot %+v\nmodel    %+v", snap, want)
	}
	if p.ID() != want.ID || p.SellerID() != want.SellerID || p.CatalogItemID() != want.CatalogItemID || p.CoverDays() != want.CoverDays ||
		p.WindowDays() != want.WindowDays || p.Basis() != m.basis || p.State() != m.state || p.Version() != m.version ||
		!reflect.DeepEqual(p.Suggestions(), want.Suggestions) {
		t.Fatalf("getters disagree with the model %+v", want)
	}
	back, err := placementplan.Restore(snap)
	if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
		t.Fatalf("Restore(Snapshot()) in %s: %v", m.state, err)
	}
}

func placementSuggestion(i, units int) placementplan.Suggestion {
	return placementplan.Suggestion{NodeID: "node-" + strconv.Itoa(i), RegionID: "region-" + strconv.Itoa(i%2), SuggestedUnits: units,
		Evidence: placementplan.Evidence{RegionDemandUnits: units, NodeAvailabilityUnits: i, CoverDays: placementplan.MaxCoverDays}}
}

func drawPlacementPlan(t *rapid.T) placementplan.NewPlan {
	var sugs []placementplan.Suggestion // empty (no demand anywhere) is a legal plan
	for i := range rapid.IntRange(0, 3).Draw(t, "suggestions") {
		sugs = append(sugs, placementSuggestion(i, rapid.SampledFrom([]int{1, 7, shared.MaxInt32}).Draw(t, "units")))
	}
	return placementplan.NewPlan{
		ID: "pp-1", SellerID: "seller-1", CatalogItemID: "item-1",
		CoverDays:   rapid.SampledFrom([]int{placementplan.MinCoverDays, 14, placementplan.MaxCoverDays}).Draw(t, "coverDays"),
		WindowDays:  rapid.SampledFrom([]int{1, 28}).Draw(t, "windowDays"),
		Basis:       rapid.SampledFrom([]string{"", placementplan.Basis, placementplan.BasisForecast}).Draw(t, "basis"),
		Suggestions: sugs,
	}
}

func runPlacementModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		in := drawPlacementPlan(t)
		now := time.Date(2026, 4, 2, 8, 0, 0, 0, placementZone)
		p, evs, err := placementplan.Compute(in, now)
		if err != nil || len(evs) != 1 {
			t.Fatalf("Compute(%+v): %v %v", in, evs, err)
		}
		basis := in.Basis
		if basis == "" { // empty means the first basis (ADR 0019)
			basis = placementplan.Basis
		}
		m := &placementModel{p: p, cov: cov, now: now, in: in, basis: basis, state: placementplan.Suggested, version: 1, createdAt: now.UTC()}
		want := placementplan.PlacementPlanSuggested{Header: shared.Header{Version: 1, At: now.UTC()}, PlanID: "pp-1", SellerID: "seller-1",
			CatalogItemID: "item-1", Basis: basis, Suggestions: in.Suggestions, CreatedAt: now.UTC()}
		if e := evs[0]; e.EventName() != "PlacementPlanSuggested" || e.Entity() != placementplan.Entity || e.SubjectID() != "pp-1" || !reflect.DeepEqual(e, want) {
			t.Fatalf("Compute event %+v\nwant          %+v", evs[0], want)
		}
		cov.repeat(t, map[string]func(*rapid.T){
			"accept": m.accept, "supersede": m.supersede, "computeInvalid": m.computeInvalid,
		}, m.check, func() string { return string(m.state) })
	})
}

// TestPlacementPlanModelProp: a plan computed from any valid input (empty included) raises
// one PlacementPlanSuggested carrying it, Accept is legal only from SUGGESTED, Supersede
// from SUGGESTED or ACCEPTED (keeping the acceptance), every other command is
// ErrIllegalTransition and changes nothing, each accepted command adds one version and its
// UTC instant, and every reachable state restores from its snapshot.
func TestPlacementPlanModelProp(t *testing.T) { runPlacementModel(t, nil) }

// TestPlacementPlanModelPropCoverage: the generator reaches ACCEPTED and SUPERSEDED and
// every outcome, including superseding an accepted plan.
func TestPlacementPlanModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runPlacementModel(t, cov)
	cov.require(t, []string{string(placementplan.Accepted), string(placementplan.Superseded)},
		"accept", "accept-refused", "supersede-SUGGESTED", "supersede-ACCEPTED", "supersede-refused")
}
