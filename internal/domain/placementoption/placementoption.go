// Package placementoption is the pure half of the placement options of an
// inbound plan (ADR 0023): the deterministic option ids, the effort band, the
// forecast coverage of an allocation against the placement advice, and the
// ordering and choice rules. It reads no port and holds no state.
package placementoption

import (
	"cmp"
	"slices"
	"sort"
	"strings"
)

// Kind says how an option relates to the plan.
type Kind string

// The three kinds of option.
const (
	// KindCurrent is the plan as created.
	KindCurrent Kind = "CURRENT"
	// KindBestSingle sends everything to one vendor fulfilment centre.
	KindBestSingle Kind = "BEST_SINGLE"
	// KindOptimizedSplit is NETWORK_SPLIT at an inbound cross-dock.
	KindOptimizedSplit Kind = "OPTIMIZED_SPLIT"
)

// Band is the effort of an option: how many buildings handle the shipment
// (ordinal labels, no money).
type Band string

// The effort bands. High is reserved: capacity-split-v1 stops at three nodes.
const (
	Low    Band = "LOW"
	Medium Band = "MEDIUM"
	High   Band = "HIGH"
)

// FullBps is a coverage of 100%.
const FullBps = 10000

// BandFor is the band of an option that lands on the given number of nodes.
func BandFor(nodes int) Band {
	if nodes >= 4 {
		return High
	}
	if nodes >= 2 {
		return Medium
	}
	return Low
}

// ID is the deterministic option id: CURRENT, BEST_SINGLE:<nodeId> or
// OPTIMIZED_SPLIT:<crossDockNodeId>.
func ID(k Kind, nodeID string) string {
	if k == KindCurrent {
		return string(KindCurrent)
	}
	return string(k) + ":" + nodeID
}

// ParseID is the inverse of ID; ok is false for an id no kind produces.
func ParseID(id string) (Kind, string, bool) {
	if id == string(KindCurrent) {
		return KindCurrent, "", true
	}
	kind, node, found := strings.Cut(id, ":")
	if !found || node == "" {
		return "", "", false
	}
	if Kind(kind) == KindBestSingle || Kind(kind) == KindOptimizedSplit {
		return Kind(kind), node, true
	}
	return "", "", false
}

// Suggestion is the advice of one item at one node (placementplan.Suggestion).
type Suggestion struct {
	NodeID   string
	RegionID string
	Units    int
}

// Item is one plan line: the advice for its catalogue item and the units an
// option allocates to each node.
type Item struct {
	Suggestions []Suggestion
	Allocated   map[string]int
}

// Coverage is sum(min(allocated, suggested)) / sum(suggested) over the advice,
// in basis points rounded down. An item with no advice counts in neither term;
// known is false when no item has any advice. regions are the regions of the
// advice that have allocated units at their node, sorted.
func Coverage(items []Item) (bps int, regions []string, known bool) {
	var met, total int64
	seen := map[string]bool{}
	for _, it := range items {
		for _, s := range it.Suggestions {
			if s.Units <= 0 {
				continue
			}
			got := it.Allocated[s.NodeID]
			total += int64(s.Units)
			met += int64(min(got, s.Units))
			if got > 0 && !seen[s.RegionID] {
				seen[s.RegionID] = true
				regions = append(regions, s.RegionID)
			}
		}
	}
	sort.Strings(regions)
	if total == 0 {
		return 0, nil, false
	}
	return int(met * FullBps / total), regions, true
}

// Option is one offered placement, without the facts a re-home needs (the use
// case recomputes those from the id).
type Option struct {
	ID               string
	Kind             Kind
	Current          bool
	Placement        string
	Destination      string
	Recipients       []string
	Band             Band
	CoverageBps      int
	CoverageKnown    bool
	Regions          []string
	CapacityEnforced bool
}

// Order sorts by coverage descending (an unknown coverage last), then by id.
func Order(opts []Option) {
	slices.SortStableFunc(opts, func(a, b Option) int { return rank(a, b, a.ID, b.ID) })
}

// Best picks the highest coverage (known before unknown), then the lowest
// destination node id.
func Best(cands []Option) (Option, bool) {
	if len(cands) == 0 {
		return Option{}, false
	}
	return slices.MinFunc(cands, func(a, b Option) int { return rank(a, b, a.Destination, b.Destination) }), true
}

// rank is negative when a comes before b: a known coverage before an unknown
// one, a higher coverage before a lower, then the lower tiebreak key.
func rank(a, b Option, aKey, bKey string) int {
	if a.CoverageKnown != b.CoverageKnown {
		if a.CoverageKnown {
			return -1
		}
		return 1
	}
	if c := cmp.Compare(b.CoverageBps, a.CoverageBps); c != 0 {
		return c
	}
	return cmp.Compare(aKey, bKey)
}

// Better reports whether cand has a STRICTLY higher coverage than base: an
// unknown coverage is never better, a known one beats an unknown base.
func Better(cand, base Option) bool {
	if !cand.CoverageKnown {
		return false
	}
	if !base.CoverageKnown {
		return true
	}
	return cand.CoverageBps > base.CoverageBps
}
