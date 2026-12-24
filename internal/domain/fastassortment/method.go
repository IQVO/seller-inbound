// Package fastassortment is the FastAssortmentPlan aggregate and its pure
// method: the network's advisory of WHICH items a fast node should hold in the
// volume it declared for its curated fast assortment (ADR 0020).
//
// The method is deterministic and pure: the same candidates, orders and volume
// always give the same ranked list. The plan is ADVICE. No context consumes it
// in v1 and nothing is moved because of it.
package fastassortment

import (
	"cmp"
	"math/bits"
	"sort"
)

// Method is the name of the formula; it changes only when the formula does.
const Method = "fast-assortment-v1"

// The constants of the method (ADR 0020).
const (
	// MaxCandidateItems is how many of the region's items, by demanded units,
	// enter the greedy fill.
	MaxCandidateItems = 200
	// MaxOrderItems is the most distinct items an order may have to count as a
	// co-occurrence fact: a bigger order cannot be completed from a curated
	// assortment and only adds noise.
	MaxOrderItems = 8
	// WholeOrderWeight is the score an order completed by a pick adds, in
	// cover units.
	WholeOrderWeight = 3
	// WindowDays is the demand observation window of the heat basis.
	WindowDays = 28
)

// Candidate is one item of the region and the demand behind it.
type Candidate struct {
	CatalogItemID string
	// WindowUnits are the units demanded over the input's WindowDays.
	WindowUnits int
	// UnitVolumeDm3 is the seller-declared volume of one unit; 0 = unknown.
	UnitVolumeDm3 int
}

// Input is everything the method reads.
type Input struct {
	Candidates []Candidate
	// Orders are the distinct item sets of the region's orders (BuildOrders).
	Orders     [][]string
	VolumeDm3  int
	CoverDays  int
	WindowDays int
}

// PickedItem is one item of the advised assortment.
type PickedItem struct {
	// Rank is the pick order, 1-based.
	Rank          int
	CatalogItemID string
	CoverUnits    int
	FootprintDm3  int
	// CompletedOrders are the orders this pick completed: every item of
	// them was in the assortment once this one joined.
	CompletedOrders int
	Score           int
}

// Selection is the result of Select.
type Selection struct {
	Items []PickedItem
	// UnknownVolumeItems counts the region items left out because no unit
	// volume is known.
	UnknownVolumeItems int
}

type cand struct {
	id        string
	cover     int
	footprint int
	orders    []int // indexes of the orders that contain the item
}

// Select is the greedy fill of fast-assortment-v1: repeatedly pick the item
// with the highest score per dm3, where
//
//	score = coverUnits + WholeOrderWeight x ordersCompletedByThePick
//
// until nothing that fits is left. Ties: higher coverUnits, then lower id.
func Select(in Input) Selection {
	known, unknown := splitKnown(in.Candidates)
	out := Selection{UnknownVolumeItems: unknown}
	cands := make([]*cand, len(known))
	index := make(map[string]*cand, len(known))
	for i, c := range known {
		cover := ceilDiv(c.WindowUnits*in.CoverDays, in.WindowDays)
		cands[i] = &cand{id: c.CatalogItemID, cover: cover, footprint: cover * c.UnitVolumeDm3}
		index[c.CatalogItemID] = cands[i]
	}
	missing := indexOrders(in.Orders, index)
	remaining := in.VolumeDm3
	for {
		cands = fitting(cands, remaining)
		best, score, done := bestOf(cands, missing)
		if best < 0 {
			return out
		}
		c := cands[best]
		for _, o := range c.orders {
			missing[o]--
		}
		remaining -= c.footprint
		out.Items = append(out.Items, PickedItem{Rank: len(out.Items) + 1, CatalogItemID: c.id, CoverUnits: c.cover,
			FootprintDm3: c.footprint, CompletedOrders: done, Score: score})
		cands = append(cands[:best], cands[best+1:]...)
	}
}

// splitKnown keeps the candidates with a known unit volume, the top
// MaxCandidateItems by demanded units, and counts the ones left out for lack
// of a volume.
func splitKnown(in []Candidate) (known []Candidate, unknown int) {
	for _, c := range in {
		if c.UnitVolumeDm3 < 1 {
			unknown++
			continue
		}
		known = append(known, c)
	}
	sort.Slice(known, func(i, j int) bool {
		if known[i].WindowUnits != known[j].WindowUnits {
			return known[i].WindowUnits > known[j].WindowUnits
		}
		return known[i].CatalogItemID < known[j].CatalogItemID
	})
	return known[:min(len(known), MaxCandidateItems)], unknown
}

// fitting drops the candidates that no longer fit: the room only shrinks, so
// they never fit again.
func fitting(cands []*cand, remaining int) []*cand {
	kept := cands[:0]
	for _, c := range cands {
		if c.footprint <= remaining {
			kept = append(kept, c)
		}
	}
	return kept
}

// bestOf returns the index, score and completed orders of the next pick, or
// -1 when nothing is left.
func bestOf(cands []*cand, missing []int) (best, bestScore, bestDone int) {
	best = -1
	for i, c := range cands {
		done := 0
		for _, o := range c.orders {
			if missing[o] == 1 {
				done++
			}
		}
		score := c.cover + WholeOrderWeight*done
		if best < 0 || better(score, c, bestScore, cands[best]) {
			best, bestScore, bestDone = i, score, done
		}
	}
	return best, bestScore, bestDone
}

// indexOrders links every order to the candidates it holds and counts the
// items of each order still missing from the assortment. An order with an item
// that is not a candidate can never be completed and is left unlinked.
func indexOrders(orders [][]string, index map[string]*cand) []int {
	missing := make([]int, len(orders))
	for i, items := range orders {
		all := true
		for _, it := range items {
			all = all && index[it] != nil
		}
		if !all {
			continue // never read: only the orders linked to a candidate are looked up
		}
		missing[i] = len(items)
		for _, it := range items {
			index[it].orders = append(index[it].orders, i)
		}
	}
	return missing
}

// better reports whether (score, c) beats (bestScore, best): the higher
// score per dm3, then the higher cover units, then the lower id.
func better(score int, c *cand, bestScore int, best *cand) bool {
	cmpRatio := compareRatio(score, c.footprint, bestScore, best.footprint)
	if cmpRatio < 0 {
		return false
	}
	if cmpRatio > 0 {
		return true
	}
	if c.cover < best.cover {
		return false
	}
	if c.cover > best.cover {
		return true
	}
	return cmp.Compare(c.id, best.id) == -1
}

// compareRatio compares a/b with c/d (all positive) exactly, on 128-bit
// products, so no input can overflow.
func compareRatio(a, b, c, d int) int {
	lhsHi, lhsLo := bits.Mul64(uint64(a), uint64(d)) //nolint:gosec // every operand is a positive int
	rhsHi, rhsLo := bits.Mul64(uint64(c), uint64(b)) //nolint:gosec // every operand is a positive int
	if lhsHi != rhsHi {
		return cmp64(lhsHi, rhsHi)
	}
	return cmp64(lhsLo, rhsLo)
}

func cmp64(a, b uint64) int {
	if a > b {
		return 1
	}
	if a < b {
		return -1
	}
	return 0
}

func ceilDiv(a, b int) int { return (a + b - 1) / b }
