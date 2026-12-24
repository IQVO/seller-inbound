package fastassortment_test

import (
	"errors"
	"reflect"
	"strconv"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/seller-inbound/internal/domain/fastassortment"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// assortmentZone is a non-UTC zone: every instant the plan keeps must come back in UTC.
var assortmentZone = time.FixedZone("UTC+9", 9*60*60)

// assortmentModel is the oracle of one FastAssortmentPlan: the computed values (fixed at
// Compute), the state, the version and the supersession instant.
type assortmentModel struct {
	p   *fastassortment.Plan
	cov *modelCoverage
	now time.Time

	in           fastassortment.NewPlan
	superseded   bool
	supersededAt time.Time
	version      int64
	createdAt    time.Time
}

func (m *assortmentModel) state() fastassortment.State {
	if m.superseded {
		return fastassortment.Superseded
	}
	return fastassortment.Suggested
}

func (m *assortmentModel) supersede(t *rapid.T) {
	m.now = m.now.Add(time.Duration(rapid.IntRange(0, 7200).Draw(t, "seconds")) * time.Second)
	before := m.p.Snapshot()
	err := m.p.Supersede(m.now)
	if m.superseded {
		m.cov.hit("supersede-refused")
		if !errors.Is(err, shared.ErrIllegalTransition) {
			t.Fatalf("Supersede a SUPERSEDED plan: %v, want ErrIllegalTransition", err)
		}
		if after := m.p.Snapshot(); !reflect.DeepEqual(before, after) {
			t.Fatalf("a refused Supersede changed the plan\nbefore %+v\nafter  %+v", before, after)
		}
		return
	}
	m.cov.hit("supersede")
	if err != nil {
		t.Fatalf("Supersede a SUGGESTED plan: %v", err)
	}
	m.superseded, m.supersededAt, m.version = true, m.now.UTC(), m.version+1
}

// computeInvalid: Compute refuses an input past one documented bound with ErrValidation and
// returns neither a plan nor an event. The footprint case is exactly one dm3 over the volume.
func (m *assortmentModel) computeInvalid(t *rapid.T) {
	ok := fastassortment.NewPlan{ID: "fa-2", NodeID: "node-1", RegionID: "region-1", VolumeDm3: 10, CoverDays: 1,
		Basis: fastassortment.BasisHeat, Items: []fastassortment.PickedItem{assortmentItem(1, 10)}}
	bad := map[string]func(*fastassortment.NewPlan){
		"id":       func(n *fastassortment.NewPlan) { n.ID = "" },
		"node":     func(n *fastassortment.NewPlan) { n.NodeID = "node 1" },
		"region":   func(n *fastassortment.NewPlan) { n.RegionID = "" },
		"basis":    func(n *fastassortment.NewPlan) { n.Basis = "" },
		"volume-0": func(n *fastassortment.NewPlan) { n.VolumeDm3, n.Items = 0, nil },
		"cover-0":  func(n *fastassortment.NewPlan) { n.CoverDays = fastassortment.MinCoverDays - 1 },
		"cover-29": func(n *fastassortment.NewPlan) { n.CoverDays = fastassortment.MaxCoverDays + 1 },
		"unknown":  func(n *fastassortment.NewPlan) { n.UnknownVolumeItems = -1 },
		"spread":   func(n *fastassortment.NewPlan) { n.SpreadOrders = -1 },
		"overfull": func(n *fastassortment.NewPlan) { n.VolumeDm3 = 9 },
		"rank":     func(n *fastassortment.NewPlan) { n.Items[0].Rank = 2 },
		"dup-item": func(n *fastassortment.NewPlan) {
			n.VolumeDm3, n.Items = 20, append(n.Items, assortmentItem(2, 10))
			n.Items[1].CatalogItemID = n.Items[0].CatalogItemID
		},
		"cover-unit": func(n *fastassortment.NewPlan) { n.Items[0].CoverUnits = 0 },
		"score":      func(n *fastassortment.NewPlan) { n.Items[0].Score = 0 },
		"completed":  func(n *fastassortment.NewPlan) { n.Items[0].CompletedOrders = -1 },
	}
	names := []string{"id", "node", "region", "basis", "volume-0", "cover-0", "cover-29", "unknown", "spread", "overfull", "rank", "dup-item", "cover-unit", "score", "completed"}
	name := rapid.SampledFrom(names).Draw(t, "broken")
	in := ok
	in.Items = append([]fastassortment.PickedItem(nil), ok.Items...)
	bad[name](&in)
	p, evs, err := fastassortment.Compute(in, m.now)
	if !errors.Is(err, shared.ErrValidation) || p != nil || len(evs) != 0 {
		t.Fatalf("Compute with a broken %s = %v %v %v, want ErrValidation and nothing else", name, p, evs, err)
	}
}

func (m *assortmentModel) check(t *rapid.T) {
	p := m.p
	want := fastassortment.Snapshot{ID: m.in.ID, NodeID: m.in.NodeID, RegionID: m.in.RegionID, Method: fastassortment.Method,
		Basis: m.in.Basis, VolumeDm3: m.in.VolumeDm3, CoverDays: m.in.CoverDays, Items: m.in.Items,
		UnknownVolumeItems: m.in.UnknownVolumeItems, SpreadOrders: m.in.SpreadOrders, State: m.state(),
		CreatedAt: m.createdAt, SupersededAt: m.supersededAt, Version: m.version}
	snap := p.Snapshot()
	if !reflect.DeepEqual(snap, want) {
		t.Fatalf("snapshot %+v\nmodel    %+v", snap, want)
	}
	if p.ID() != want.ID || p.NodeID() != want.NodeID || p.RegionID() != want.RegionID || !p.CreatedAt().Equal(m.createdAt) ||
		p.State() != m.state() || p.Version() != m.version || !reflect.DeepEqual(p.Items(), want.Items) {
		t.Fatalf("getters disagree with the model %+v", want)
	}
	back, err := fastassortment.Restore(snap)
	if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
		t.Fatalf("Restore(Snapshot()) in %s: %v", m.state(), err)
	}
}

func assortmentItem(rank, footprint int) fastassortment.PickedItem {
	return fastassortment.PickedItem{Rank: rank, CatalogItemID: "item-" + strconv.Itoa(rank), CoverUnits: 1, FootprintDm3: footprint, CompletedOrders: rank - 1, Score: rank}
}

// drawAssortmentPlan draws a valid plan: 0 to 4 ranked picks whose footprints fill the
// node's volume up to exactly full (the edge of "the footprints fit").
func drawAssortmentPlan(t *rapid.T) fastassortment.NewPlan {
	var items []fastassortment.PickedItem
	total := 0
	for i := range rapid.IntRange(0, 4).Draw(t, "picks") {
		fp := rapid.IntRange(1, 50).Draw(t, "footprint")
		items = append(items, assortmentItem(i+1, fp))
		total += fp
	}
	return fastassortment.NewPlan{
		ID: "fa-1", NodeID: "node-1", RegionID: "region-1",
		VolumeDm3:          max(1, total) + rapid.SampledFrom([]int{0, 0, 1, 500}).Draw(t, "slack"),
		CoverDays:          rapid.SampledFrom([]int{fastassortment.MinCoverDays, fastassortment.DefaultCoverDays, fastassortment.MaxCoverDays}).Draw(t, "coverDays"),
		Basis:              rapid.SampledFrom([]string{fastassortment.BasisHeat, fastassortment.BasisForecast}).Draw(t, "basis"),
		Items:              items,
		UnknownVolumeItems: rapid.IntRange(0, 3).Draw(t, "unknown"),
		SpreadOrders:       rapid.IntRange(0, 3).Draw(t, "spread"),
	}
}

// checkAssortmentSuggested: the one event of Compute is FastAssortmentSuggested about fa-1 at
// version 1, at the UTC instant, carrying exactly the computed plan.
func checkAssortmentSuggested(t *rapid.T, ev shared.Event, in fastassortment.NewPlan, now time.Time) {
	if ev.EventName() != "FastAssortmentSuggested" || ev.Entity() != fastassortment.Entity || ev.SubjectID() != "fa-1" {
		t.Fatalf("Compute event %s/%s about %s", ev.EventName(), ev.Entity(), ev.SubjectID())
	}
	want := fastassortment.FastAssortmentSuggested{Header: shared.Header{Version: 1, At: now.UTC()}, PlanID: "fa-1",
		NodeID: in.NodeID, RegionID: in.RegionID, Method: fastassortment.Method, Basis: in.Basis, VolumeDm3: in.VolumeDm3,
		CoverDays: in.CoverDays, Items: in.Items, UnknownVolumeItems: in.UnknownVolumeItems, SpreadOrders: in.SpreadOrders, CreatedAt: now.UTC()}
	if !reflect.DeepEqual(ev, want) {
		t.Fatalf("Compute event %+v\nwant          %+v", ev, want)
	}
}

func runAssortmentModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		in := drawAssortmentPlan(t)
		now := time.Date(2026, 6, 3, 7, 0, 0, 0, assortmentZone)
		p, evs, err := fastassortment.Compute(in, now)
		if err != nil || len(evs) != 1 {
			t.Fatalf("Compute(%+v): %v %v", in, evs, err)
		}
		m := &assortmentModel{p: p, cov: cov, now: now, in: in, version: 1, createdAt: now.UTC()}
		checkAssortmentSuggested(t, evs[0], in, now)
		cov.repeat(t, map[string]func(*rapid.T){
			"supersede": m.supersede, "computeInvalid": m.computeInvalid,
		}, m.check, func() string { return string(m.state()) })
	})
}

// TestFastAssortmentPlanModelProp: a plan computed from any valid input (no picks, or picks
// that fill the volume exactly) raises one FastAssortmentSuggested carrying it, Supersede is
// legal once with the UTC instant and one more version, a second Supersede is
// ErrIllegalTransition and changes nothing, an input past any one bound is ErrValidation,
// and every reachable state restores from its snapshot.
func TestFastAssortmentPlanModelProp(t *testing.T) { runAssortmentModel(t, nil) }

// TestFastAssortmentPlanModelPropCoverage: the generator reaches SUPERSEDED and both outcomes.
func TestFastAssortmentPlanModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runAssortmentModel(t, cov)
	cov.require(t, []string{string(fastassortment.Superseded)}, "supersede", "supersede-refused")
}
