package network

import (
	"reflect"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// replayEvent is one network-management fact as the consumers fold it into the local Node
// replica (ADR 0002: the replica is a projection, events can repeat and the profile
// revisions can arrive out of order).
type replayEvent struct {
	kind     string // registered, activated, suspended, retired, profile
	nodeType string
	subtype  string
	operator string
	region   string
	revision int
	limits   *InboundLimits
	fast     int
}

func drawReplayEvent(t *rapid.T) replayEvent {
	e := replayEvent{kind: rapid.SampledFrom([]string{"registered", "activated", "suspended", "retired", "profile", "profile"}).Draw(t, "kind")}
	switch e.kind {
	case "registered":
		e.nodeType = rapid.SampledFrom([]string{TypeFulfillmentCenter, TypeInboundCrossDock, "SORT_CENTER"}).Draw(t, "type")
		e.subtype = rapid.SampledFrom([]string{"", "", "RESERVE"}).Draw(t, "subtype")
		e.operator = rapid.SampledFrom([]string{"", OperatorNetwork, OperatorVendor}).Draw(t, "operator")
		e.region = rapid.SampledFrom([]string{"", "region-a", "region-b"}).Draw(t, "region")
	case "profile":
		e.revision = rapid.IntRange(0, 6).Draw(t, "revision")
		e.limits = &InboundLimits{MaxCartonWeightG: e.revision * 1000, MonthlyVolumeDm3: e.revision}
		e.fast = e.revision * 10
	}
	return e
}

func (e replayEvent) apply(t *rapid.T, n Node) Node {
	switch e.kind {
	case "registered":
		out, err := n.RegisteredAs("node-1", e.nodeType, e.subtype, e.operator, e.region)
		if err != nil {
			t.Fatalf("RegisteredAs(%+v): %v", e, err)
		}
		return out
	case "activated":
		return n.Activated("node-1")
	case "suspended":
		return n.Suspended("node-1")
	case "retired":
		return n.Retired("node-1")
	default:
		return n.ProfileDeclaredFast("node-1", e.revision, e.limits, e.fast)
	}
}

// replayModel is the oracle of the replica: the last status event wins unless the node was
// retired (terminal), registration keeps an earlier subtype / operator / region it does not
// name, and the profile is the one of the highest revision seen (the first to arrive at that
// revision; revision 0 is never newer than nothing).
func replayModel(events []replayEvent) Node {
	var n Node
	retired, maxRev := false, 0
	for _, e := range events {
		n.ID = "node-1"
		switch e.kind {
		case "registered":
			n.Type = e.nodeType
			n.Subtype = firstNonEmpty(e.subtype, n.Subtype)
			n.Operator = firstNonEmpty(e.operator, n.Operator)
			n.RegionID = firstNonEmpty(e.region, n.RegionID)
			if n.Status == "" {
				n.Status = NodeProposed
			}
		case "activated", "suspended", "retired":
			if !retired {
				n.Status = map[string]NodeStatus{"activated": NodeActive, "suspended": NodeSuspended, "retired": NodeRetired}[e.kind]
			}
			retired = n.Status == NodeRetired
		case "profile":
			if e.revision > maxRev {
				maxRev, n.ProfileRevision, n.Limits, n.FastAssortmentVolumeDm3 = e.revision, e.revision, e.limits, e.fast
			}
		}
	}
	return n
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func replay(t *rapid.T, events []replayEvent) Node {
	var n Node
	for _, e := range events {
		n = e.apply(t, n)
	}
	return n
}

// TestNodeReplicaReplayProp: folding any sequence of network events gives the model's
// replica; a redelivered event (the same event applied twice in a row) changes nothing; and
// delivering the profile declarations in another order (status events kept in order) gives
// the same profile: the newest revision wins whatever the arrival order.
func TestNodeReplicaReplayProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		events := rapid.SliceOfN(rapid.Custom(drawReplayEvent), 0, 20).Draw(t, "events")
		got := replay(t, events)
		if want := replayModel(events); !reflect.DeepEqual(got, want) {
			t.Fatalf("replica %+v\nmodel   %+v", got, want)
		}
		if len(events) > 0 {
			i := rapid.IntRange(0, len(events)-1).Draw(t, "redelivered")
			dup := append(append(append([]replayEvent(nil), events[:i+1]...), events[i]), events[i+1:]...)
			if again := replay(t, dup); !reflect.DeepEqual(again, got) {
				t.Fatalf("redelivering event %d (%+v) changed the replica\n%+v\n%+v", i, events[i], again, got)
			}
		}
		var profiles, rest []replayEvent
		for _, e := range events {
			if e.kind == "profile" {
				profiles = append(profiles, e)
			} else {
				rest = append(rest, e)
			}
		}
		reordered := replay(t, append(rest, rapid.Permutation(profiles).Draw(t, "profile order")...))
		if reordered.ProfileRevision != got.ProfileRevision || reordered.FastAssortmentVolumeDm3 != got.FastAssortmentVolumeDm3 ||
			!reflect.DeepEqual(reordered.Limits, got.Limits) || reordered.Status != got.Status {
			t.Fatalf("profile arrival order changed the replica: %+v vs %+v", reordered, got)
		}
	})
}

// packFact is one CatalogPackaging fact for one pack level: a declaration (with its units) or
// a retirement.
type packFact struct {
	retire bool
	units  int
	at     time.Time
}

const packGTIN = "00614141000012"

// foldPack folds facts in order the way the consumer does, from no row.
func foldPack(t *rapid.T, fs []packFact) *PackLevel {
	var cur *PackLevel
	for _, f := range fs {
		var next PackLevel
		var err error
		if f.retire {
			next, err = Retire(cur, "item-1", Case, packGTIN, f.at)
		} else {
			next, err = Declare(cur, "item-1", Case, packGTIN, "", f.units, f.at)
		}
		if err != nil {
			t.Fatalf("fold %+v: %v", f, err)
		}
		cur = &next
	}
	return cur
}

// TestPackLevelReplayProp: for any sequence of declarations and retirements of one pack
// level, the level is active exactly when it was never retired (a retirement is never undone
// by a later declaration), it carries the last declaration's units, and a redelivered fact
// changes nothing.
func TestPackLevelReplayProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		facts := rapid.SliceOfN(rapid.Custom(func(t *rapid.T) packFact {
			return packFact{retire: rapid.Bool().Draw(t, "retire"), units: rapid.IntRange(1, 48).Draw(t, "units"),
				at: at.Add(time.Duration(rapid.IntRange(0, 1000).Draw(t, "minute")) * time.Minute)}
		}), 1, 12).Draw(t, "facts")
		got := foldPack(t, facts)
		retired, units, declared := false, 0, false
		for _, f := range facts {
			retired = retired || f.retire
			if !f.retire {
				units, declared = f.units, true
			}
		}
		if got.Active == retired || (declared && got.UnitsPerPack != units) || got.GTIN != packGTIN || got.CatalogItemID != "item-1" || got.Level != Case {
			t.Fatalf("pack level %+v after %+v: want active=%v units=%d", *got, facts, !retired, units)
		}
		i := rapid.IntRange(0, len(facts)-1).Draw(t, "redelivered")
		dup := append(append(append([]packFact(nil), facts[:i+1]...), facts[i]), facts[i+1:]...)
		if again := foldPack(t, dup); !reflect.DeepEqual(*again, *got) {
			t.Fatalf("redelivering fact %d changed the level: %+v vs %+v", i, *again, *got)
		}
	})
}
