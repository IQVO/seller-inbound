package fastassortment_test

import (
	"errors"
	"testing"
	"time"

	fa "github.com/claudioed/seller-inbound/internal/domain/fastassortment"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

var now = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)

func items() []fa.PickedItem {
	return []fa.PickedItem{
		{Rank: 1, CatalogItemID: "a", CoverUnits: 10, FootprintDm3: 40, CompletedOrders: 0, Score: 10},
		{Rank: 2, CatalogItemID: "b", CoverUnits: 5, FootprintDm3: 60, CompletedOrders: 1, Score: 8},
	}
}

func newPlan() fa.NewPlan {
	return fa.NewPlan{ID: "fap-1", NodeID: "fc-a", RegionID: "reg-east", VolumeDm3: 100, CoverDays: 7, Basis: fa.BasisHeat,
		Items: items(), UnknownVolumeItems: 2, SpreadOrders: 3}
}

func TestComputeRecordsASuggestedPlanAndRaisesTheEvent(t *testing.T) {
	p, evs, err := fa.Compute(newPlan(), now)
	if err != nil {
		t.Fatal(err)
	}
	sn := p.Snapshot()
	if sn.State != fa.Suggested || sn.Version != 1 || sn.Method != fa.Method || sn.CreatedAt != now || len(sn.Items) != 2 ||
		sn.UnknownVolumeItems != 2 || sn.SpreadOrders != 3 {
		t.Fatalf("snapshot = %+v", sn)
	}
	assertSuggested(t, evs)
}

func assertSuggested(t *testing.T, evs []shared.Event) {
	t.Helper()
	if len(evs) != 1 {
		t.Fatalf("events = %d", len(evs))
	}
	ev, ok := evs[0].(fa.FastAssortmentSuggested)
	if !ok || ev.EventName() != "FastAssortmentSuggested" || ev.Entity() != "fastassortmentplan" || ev.SubjectID() != "fap-1" ||
		ev.NodeID != "fc-a" || ev.Method != fa.Method || ev.OccurredAt() != now || ev.Version != 1 {
		t.Fatalf("event = %+v", evs[0])
	}
}

func TestComputeAllowsAnEmptyPlan(t *testing.T) {
	in := newPlan()
	in.Items = nil
	if _, evs, err := fa.Compute(in, now); err != nil || len(evs) != 1 {
		t.Fatalf("empty plan: %v %d", err, len(evs))
	}
}

func TestComputeRefusesWhatTheInvariantsForbid(t *testing.T) {
	cases := map[string]func(*fa.NewPlan){
		"bad plan id":            func(n *fa.NewPlan) { n.ID = "" },
		"bad node id":            func(n *fa.NewPlan) { n.NodeID = "" },
		"bad region id":          func(n *fa.NewPlan) { n.RegionID = "" },
		"zero volume":            func(n *fa.NewPlan) { n.VolumeDm3 = 0 },
		"cover days zero":        func(n *fa.NewPlan) { n.CoverDays = 0 },
		"cover days 29":          func(n *fa.NewPlan) { n.CoverDays = 29 },
		"unknown basis":          func(n *fa.NewPlan) { n.Basis = "x" },
		"negative unknown":       func(n *fa.NewPlan) { n.UnknownVolumeItems = -1 },
		"negative spread":        func(n *fa.NewPlan) { n.SpreadOrders = -1 },
		"rank gap":               func(n *fa.NewPlan) { n.Items[1].Rank = 3 },
		"duplicate item":         func(n *fa.NewPlan) { n.Items[1].CatalogItemID = "a" },
		"bad item id":            func(n *fa.NewPlan) { n.Items[0].CatalogItemID = "" },
		"zero cover units":       func(n *fa.NewPlan) { n.Items[0].CoverUnits = 0 },
		"zero footprint":         func(n *fa.NewPlan) { n.Items[0].FootprintDm3 = 0 },
		"negative orders":        func(n *fa.NewPlan) { n.Items[0].CompletedOrders = -1 },
		"zero score":             func(n *fa.NewPlan) { n.Items[0].Score = 0 },
		"footprints over volume": func(n *fa.NewPlan) { n.VolumeDm3 = 99 },
	}
	for name, mutate := range cases {
		in := newPlan()
		in.Items = items()
		mutate(&in)
		if _, _, err := fa.Compute(in, now); !errors.Is(err, shared.ErrValidation) {
			t.Errorf("%s: err = %v, want validation", name, err)
		}
	}
}

func TestComputeAcceptsTheBoundaries(t *testing.T) {
	for _, days := range []int{fa.MinCoverDays, fa.MaxCoverDays} {
		in := newPlan()
		in.CoverDays = days
		if _, _, err := fa.Compute(in, now); err != nil {
			t.Errorf("coverDays %d: %v", days, err)
		}
	}
	in := newPlan()
	in.VolumeDm3 = 100 // footprints sum to exactly 100
	in.Basis = fa.BasisForecast
	if _, _, err := fa.Compute(in, now); err != nil {
		t.Errorf("exact volume and the forecast basis: %v", err)
	}
}

func TestSupersedeOnceAndRestoreRoundTrips(t *testing.T) {
	p, _, _ := fa.Compute(newPlan(), now)
	later := now.Add(time.Hour)
	if err := p.Supersede(later); err != nil {
		t.Fatal(err)
	}
	if p.State() != fa.Superseded || p.Version() != 2 {
		t.Fatalf("state = %s version = %d", p.State(), p.Version())
	}
	if err := p.Supersede(later); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Fatalf("second supersede err = %v", err)
	}
	back, err := fa.Restore(p.Snapshot())
	if err != nil || back.Snapshot().SupersededAt != later {
		t.Fatalf("restore = %v %v", back, err)
	}
	bad := p.Snapshot()
	bad.SupersededAt = time.Time{}
	if _, err := fa.Restore(bad); !errors.Is(err, shared.ErrInvalidSnapshot) {
		t.Fatalf("superseded without a time: err = %v", err)
	}
	bad = p.Snapshot()
	bad.State = fa.Suggested
	if _, err := fa.Restore(bad); !errors.Is(err, shared.ErrInvalidSnapshot) {
		t.Fatalf("suggested with supersededAt: err = %v", err)
	}
	bad.State, bad.SupersededAt = "WEIRD", time.Time{}
	if _, err := fa.Restore(bad); !errors.Is(err, shared.ErrInvalidSnapshot) {
		t.Fatalf("unknown state: err = %v", err)
	}
}

func TestAccessorsAndCopiesDoNotAlias(t *testing.T) {
	p, _, _ := fa.Compute(newPlan(), now)
	got := p.Items()
	got[0].CatalogItemID = "mutated"
	if p.Items()[0].CatalogItemID != "a" {
		t.Fatal("Items must return a copy")
	}
	if p.ID() != "fap-1" || p.NodeID() != "fc-a" || p.RegionID() != "reg-east" || p.CreatedAt() != now {
		t.Fatalf("accessors: %v %v %v %v", p.ID(), p.NodeID(), p.RegionID(), p.CreatedAt())
	}
}

func TestComputeAcceptsTheSmallestLegalValues(t *testing.T) {
	in := fa.NewPlan{ID: "fap-1", NodeID: "fc-a", RegionID: "reg-east", VolumeDm3: 1, CoverDays: 1, Basis: fa.BasisHeat,
		Items: []fa.PickedItem{{Rank: 1, CatalogItemID: "a", CoverUnits: 1, FootprintDm3: 1, CompletedOrders: 0, Score: 1}}}
	if _, _, err := fa.Compute(in, now); err != nil {
		t.Fatalf("the smallest legal plan: %v", err)
	}
	in.Items = nil // no unknown items, no spread orders, no items: legal too
	if _, _, err := fa.Compute(in, now); err != nil {
		t.Fatalf("an empty plan with zero counters: %v", err)
	}
}
