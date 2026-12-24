package fastassortment_test

import (
	"reflect"
	"strconv"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/seller-inbound/internal/domain/fastassortment"
)

// selectInput draws a region: 0 to 8 items (some without a unit volume), orders over them and
// over an item that is not a candidate, a node volume and the cover / window days.
func selectInput(t *rapid.T) fastassortment.Input {
	in := fastassortment.Input{VolumeDm3: rapid.IntRange(1, 400).Draw(t, "volume"),
		CoverDays:  rapid.IntRange(fastassortment.MinCoverDays, fastassortment.MaxCoverDays).Draw(t, "cover"),
		WindowDays: rapid.SampledFrom([]int{1, 7, fastassortment.WindowDays}).Draw(t, "window")}
	ids := []string{"off-region"}
	for i := range rapid.IntRange(0, 8).Draw(t, "items") {
		id := "item-" + strconv.Itoa(i)
		ids = append(ids, id)
		in.Candidates = append(in.Candidates, fastassortment.Candidate{CatalogItemID: id,
			WindowUnits:   rapid.IntRange(1, 60).Draw(t, "units"),
			UnitVolumeDm3: rapid.SampledFrom([]int{0, 1, 1, 2, 5, 30}).Draw(t, "unitVolume")})
	}
	for range rapid.IntRange(0, 6).Draw(t, "orders") {
		in.Orders = append(in.Orders, rapid.SliceOfNDistinct(rapid.SampledFrom(ids), 1, 3, rapid.ID[string]).Draw(t, "order"))
	}
	return in
}

// selectFootprint is the ADR 0020 footprint of a candidate: ceil(units x cover / window)
// cover units of its unit volume.
func selectFootprint(in fastassortment.Input, c fastassortment.Candidate) int {
	cover := (c.WindowUnits*in.CoverDays + in.WindowDays - 1) / in.WindowDays
	return cover * c.UnitVolumeDm3
}

// TestSelectFillsTheVolumeGreedilyProp: the advised items are distinct known-volume
// candidates ranked 1..n, carry their ADR footprint, fit the node's volume together, and the
// fill is maximal: every known candidate left out no longer fits in the room that is left.
// The selection is a legal FastAssortmentPlan (Compute accepts it), and the items without a
// unit volume are counted.
func TestSelectFillsTheVolumeGreedilyProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		in := selectInput(t)
		sel := fastassortment.Select(in)
		used, picked := selectCheckPicks(t, in, sel)
		selectCheckGreedyChoices(t, in, sel)
		for _, c := range in.Candidates {
			if c.UnitVolumeDm3 >= 1 && !picked[c.CatalogItemID] && selectFootprint(in, c) <= in.VolumeDm3-used {
				t.Fatalf("candidate %+v (footprint %d) still fits the %d dm3 left but was not picked", c, selectFootprint(in, c), in.VolumeDm3-used)
			}
		}
		if _, _, err := fastassortment.Compute(fastassortment.NewPlan{ID: "fa-sel", NodeID: "node-1", RegionID: "region-1",
			VolumeDm3: in.VolumeDm3, CoverDays: in.CoverDays, Basis: fastassortment.BasisHeat, Items: sel.Items,
			UnknownVolumeItems: sel.UnknownVolumeItems}, time.Unix(0, 0)); err != nil {
			t.Fatalf("the selection is not a legal plan: %v (%+v)", err, sel)
		}
	})
}

// selectCheckPicks: every pick is a fresh known-volume candidate, ranked in order, with its
// footprint and its score; together they fit the volume, and the unknown-volume items are counted.
func selectCheckPicks(t *rapid.T, in fastassortment.Input, sel fastassortment.Selection) (int, map[string]bool) {
	byID := map[string]fastassortment.Candidate{}
	unknown := 0
	for _, c := range in.Candidates {
		byID[c.CatalogItemID] = c
		if c.UnitVolumeDm3 < 1 {
			unknown++
		}
	}
	used, picked := 0, map[string]bool{}
	for i, it := range sel.Items {
		c, ok := byID[it.CatalogItemID]
		if !ok || c.UnitVolumeDm3 < 1 || picked[it.CatalogItemID] || it.Rank != i+1 || it.FootprintDm3 != selectFootprint(in, c) {
			t.Fatalf("pick %d = %+v is not a fresh known candidate with its footprint (%+v)", i, it, sel.Items)
		}
		if it.Score != it.CoverUnits+fastassortment.WholeOrderWeight*it.CompletedOrders {
			t.Fatalf("pick %+v: score is not cover + %d x completed orders", it, fastassortment.WholeOrderWeight)
		}
		picked[it.CatalogItemID] = true
		used += it.FootprintDm3
	}
	if used > in.VolumeDm3 || sel.UnknownVolumeItems != unknown {
		t.Fatalf("selection uses %d of %d dm3, unknown %d want %d", used, in.VolumeDm3, sel.UnknownVolumeItems, unknown)
	}
	return used, picked
}

// selectCheckGreedyChoices replays the ranked list against a naive oracle of ADR 0020's
// greedy step: at each pick, no other known candidate that still fits beats the pick on
// (score per dm3, then cover units, then the lower id), where a candidate's score is its cover
// units plus WholeOrderWeight per order it would complete (an order counts only when every
// item of it is a known candidate).
func selectCheckGreedyChoices(t *rapid.T, in fastassortment.Input, sel fastassortment.Selection) {
	known := map[string]fastassortment.Candidate{}
	for _, c := range in.Candidates {
		if c.UnitVolumeDm3 >= 1 {
			known[c.CatalogItemID] = c
		}
	}
	picked := map[string]bool{}
	completes := func(id string) int { return selectCompletes(in, known, picked, id) }
	room := in.VolumeDm3
	for _, p := range sel.Items {
		pc := known[p.CatalogItemID]
		if p.CompletedOrders != completes(p.CatalogItemID) || p.CoverUnits != selectFootprint(in, pc)/pc.UnitVolumeDm3 {
			t.Fatalf("pick %+v: completes %d orders, cover %d by the oracle", p, completes(p.CatalogItemID), selectFootprint(in, pc)/pc.UnitVolumeDm3)
		}
		for id, c := range known {
			fp := selectFootprint(in, c)
			if picked[id] || id == p.CatalogItemID || fp > room {
				continue
			}
			if cover := fp / c.UnitVolumeDm3; selectBeats(cover+fastassortment.WholeOrderWeight*completes(id), fp, cover, id, p) {
				t.Fatalf("rank %d picked %+v but %s (footprint %d, cover %d) beats it", p.Rank, p, id, fp, cover)
			}
		}
		picked[p.CatalogItemID] = true
		room -= p.FootprintDm3
	}
}

// selectCompletes counts the orders holding id whose every other item is already picked (an
// order with an item that is not a known candidate never completes).
func selectCompletes(in fastassortment.Input, known map[string]fastassortment.Candidate, picked map[string]bool, id string) int {
	n := 0
	for _, o := range in.Orders {
		ok, has := true, false
		for _, it := range o {
			_, isKnown := known[it]
			has = has || it == id
			ok = ok && isKnown && (it == id || picked[it])
		}
		if has && ok {
			n++
		}
	}
	return n
}

// selectBeats: (score, footprint, cover, id) beats pick p on score per dm3, then cover, then the lower id.
func selectBeats(score, fp, cover int, id string, p fastassortment.PickedItem) bool {
	lhs, rhs := int64(score)*int64(p.FootprintDm3), int64(p.Score)*int64(fp)
	if lhs != rhs {
		return lhs > rhs
	}
	if cover != p.CoverUnits {
		return cover > p.CoverUnits
	}
	return id < p.CatalogItemID
}

// TestSelectIgnoresInputOrderProp (metamorphic, ADR 0020 "deterministic"): shuffling the
// candidates, the orders and the items inside each order gives the same ranked list.
func TestSelectIgnoresInputOrderProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		in := selectInput(t)
		want := fastassortment.Select(in)
		shuffled := in
		shuffled.Candidates = rapid.Permutation(in.Candidates).Draw(t, "candidate order")
		shuffled.Orders = nil
		for _, o := range rapid.Permutation(in.Orders).Draw(t, "order order") {
			shuffled.Orders = append(shuffled.Orders, rapid.Permutation(o).Draw(t, "item order"))
		}
		if got := fastassortment.Select(shuffled); !reflect.DeepEqual(got, want) {
			t.Fatalf("input order changed the selection\n got  %+v\n want %+v", got, want)
		}
	})
}
