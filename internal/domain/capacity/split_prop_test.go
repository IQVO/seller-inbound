package capacity_test

import (
	"errors"
	"testing"

	"pgregory.net/rapid"

	"github.com/claudioed/seller-inbound/internal/domain/capacity"
)

// splitDraw is one random network-split question: 1 to 4 plan lines, 1 to 5 candidate
// fulfilment centres (limit 0 = unknown), a tier factor and the dm3 already reserved per node.
type splitDraw struct {
	lines      []capacity.SplitLine
	candidates []capacity.Candidate
	factor     int
	reserved   map[string]int64
}

func drawSplit(t *rapid.T) splitDraw {
	d := splitDraw{reserved: map[string]int64{}}
	for i := range rapid.IntRange(1, 4).Draw(t, "lines") {
		d.lines = append(d.lines, capacity.SplitLine{LineNo: i + 1, QtyEaches: rapid.OneOf(rapid.IntRange(1, 5), rapid.IntRange(1, 100000)).Draw(t, "qty")})
	}
	ids := rapid.SliceOfNDistinct(rapid.SampledFrom([]string{"fc-a", "fc-b", "fc-c", "fc-d", "fc-e"}), 1, 5, rapid.ID[string]).Draw(t, "nodes")
	for _, id := range ids {
		limit := rapid.SampledFrom([]int{0, 1, 10, 500, 100000, 100000}).Draw(t, "limit")
		d.candidates = append(d.candidates, capacity.Candidate{NodeID: id, LimitDm3: limit})
		d.reserved[id] = rapid.SampledFrom([]int64{0, 0, 0, 1, 10, 499, 500, 200000}).Draw(t, "reserved")
	}
	d.factor = rapid.SampledFrom([]int{capacity.TierFactorGoodBps, capacity.TierFactorWatchBps, capacity.TierFactorAtRiskBps}).Draw(t, "factor")
	return d
}

// remaining is the documented room of a node: its tier-scaled monthly limit minus what is
// already reserved there.
func (d splitDraw) remaining(c capacity.Candidate) int64 {
	return int64(c.LimitDm3)*int64(d.factor)/10000 - d.reserved[c.NodeID]
}

// TestSplitConservesEveryLineProp: whatever the candidates, Split hands out every each of every
// line exactly once (the targets of a line add up to its quantity), only to candidates, never
// a zero share, to at most NetworkSplitMaxNodes nodes, line by line in node-id order with no
// node twice on a line. When every limit is known and some node has room, no each goes to a
// full node and the limits are reported known.
func TestSplitConservesEveryLineProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		d := drawSplit(t)
		targets, known := capacity.Split(d.lines, d.candidates, d.factor, d.reserved)
		perLine, nodes := splitCheckTargets(t, d, targets)
		for _, l := range d.lines {
			if perLine[l.LineNo] != l.QtyEaches {
				t.Fatalf("line %d: %d eaches handed out, want %d (%+v)", l.LineNo, perLine[l.LineNo], l.QtyEaches, targets)
			}
		}
		if len(nodes) > capacity.NetworkSplitMaxNodes {
			t.Fatalf("%d nodes used, at most %d", len(nodes), capacity.NetworkSplitMaxNodes)
		}
		wantKnown := splitRoomy(d)
		if len(d.candidates) == 1 {
			wantKnown = d.candidates[0].LimitDm3 > 0
		}
		if known != wantKnown {
			t.Fatalf("known=%v, want %v (one candidate: its limit is known; several: every limit known and some room)", known, wantKnown)
		}
	})
}

// splitCheckTargets checks every target on its own (a positive share of a candidate, line by
// line in node-id order, never a full node while another has room) and sums them per line.
func splitCheckTargets(t *rapid.T, d splitDraw, targets []capacity.Target) (map[int]int, map[string]bool) {
	byID := map[string]capacity.Candidate{}
	for _, c := range d.candidates {
		byID[c.NodeID] = c
	}
	perLine, nodes := map[int]int{}, map[string]bool{}
	for i, tg := range targets {
		c, ok := byID[tg.NodeID]
		if !ok || tg.QtyEaches < 1 {
			t.Fatalf("target %+v: not a candidate or not positive", tg)
		}
		if i > 0 && !splitOrdered(targets[i-1], tg) {
			t.Fatalf("targets are not in line, then node-id order without repeats: %+v", targets)
		}
		if splitRoomy(d) && d.remaining(c) <= 0 {
			t.Fatalf("target %+v goes to a full node (remaining %d) although another has room", tg, d.remaining(c))
		}
		perLine[tg.LineNo] += tg.QtyEaches
		nodes[tg.NodeID] = true
	}
	return perLine, nodes
}

// splitOrdered: b follows a in the documented order (line order, then node id, no repeat).
func splitOrdered(a, b capacity.Target) bool {
	if a.LineNo != b.LineNo {
		return a.LineNo < b.LineNo
	}
	return a.NodeID < b.NodeID
}

// splitRoomy: several candidates, every limit known and at least one node with room.
func splitRoomy(d splitDraw) bool {
	if len(d.candidates) < 2 {
		return false
	}
	room := false
	for _, c := range d.candidates {
		if c.LimitDm3 <= 0 {
			return false
		}
		room = room || d.remaining(c) > 0
	}
	return room
}

// TestSplitIgnoresCandidateOrderProp: the split depends on the candidates, not on the order
// they were listed in (a metamorphic relation: shuffling the input changes nothing).
func TestSplitIgnoresCandidateOrderProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		d := drawSplit(t)
		want, wantKnown := capacity.Split(d.lines, d.candidates, d.factor, d.reserved)
		shuffled := rapid.Permutation(d.candidates).Draw(t, "order")
		got, gotKnown := capacity.Split(d.lines, shuffled, d.factor, d.reserved)
		if gotKnown != wantKnown || len(got) != len(want) {
			t.Fatalf("shuffled candidates changed the split: %+v %v vs %+v %v", got, gotKnown, want, wantKnown)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("shuffled candidates changed target %d: %+v vs %+v", i, got[i], want[i])
			}
		}
	})
}

// TestCheckIsMonotoneProp: Check refuses exactly with ErrInboundCapacityExceeded; a plan that
// fits still fits with less reserved or a smaller volume, a refused one stays refused with
// more reserved; an unknown limit or an unknown volume never refuses; the edge (reserved +
// volume == limit) fits.
func TestCheckIsMonotoneProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		limit := rapid.Int64Range(0, 1_000_000).Draw(t, "limit")
		reserved := rapid.Int64Range(0, 1_000_000).Draw(t, "reserved")
		volume := rapid.Int64Range(0, 1_000_000).Draw(t, "volume")
		less := rapid.Int64Range(0, reserved).Draw(t, "less")
		err := capacity.Check(limit, reserved, volume)
		if err != nil && !errors.Is(err, capacity.ErrInboundCapacityExceeded) {
			t.Fatalf("Check: %v, want ErrInboundCapacityExceeded", err)
		}
		if (limit == 0 || volume == 0) && err != nil {
			t.Fatalf("Check(%d, %d, %d) refused although the limit or the volume is unknown", limit, reserved, volume)
		}
		if err == nil && capacity.Check(limit, less, volume) != nil {
			t.Fatalf("fits with %d reserved, refused with %d", reserved, less)
		}
		if err != nil && capacity.Check(limit, reserved+1, volume) == nil {
			t.Fatalf("refused with %d reserved, fits with one more", reserved)
		}
		if limit > 0 && volume > 0 && volume <= limit && capacity.Check(limit, limit-volume, volume) != nil {
			t.Fatalf("reserved + volume == limit must fit (limit %d volume %d)", limit, volume)
		}
	})
}

// TestLimitScalesWithTheTierProp: the tier-scaled limit is the declared volume at a GOOD tier,
// never more than it, monotone in the tier factor and in the declared volume, and 0 (unknown)
// for an undeclared volume.
func TestLimitScalesWithTheTierProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		v := rapid.IntRange(-5, 10_000_000).Draw(t, "volume")
		more := v + rapid.IntRange(0, 1000).Draw(t, "more")
		good, watch, risk := capacity.LimitDm3(v, capacity.TierFactorGoodBps), capacity.LimitDm3(v, capacity.TierFactorWatchBps), capacity.LimitDm3(v, capacity.TierFactorAtRiskBps)
		if v <= 0 {
			if good != 0 || watch != 0 || risk != 0 {
				t.Fatalf("undeclared volume %d: limits %d %d %d, want 0", v, good, watch, risk)
			}
			return
		}
		if good != int64(v) || watch > good || risk > watch || risk < 0 {
			t.Fatalf("volume %d: good %d watch %d at-risk %d", v, good, watch, risk)
		}
		if capacity.LimitDm3(more, capacity.TierFactorWatchBps) < watch {
			t.Fatalf("a larger volume %d gave a smaller limit than %d", more, v)
		}
	})
}
