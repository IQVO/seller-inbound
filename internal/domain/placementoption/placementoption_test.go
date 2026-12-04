package placementoption

import (
	"reflect"
	"testing"
)

func TestBandForCountsTheReceivingNodes(t *testing.T) {
	cases := []struct {
		nodes int
		want  Band
	}{{0, Low}, {1, Low}, {2, Medium}, {3, Medium}, {4, High}, {9, High}}
	for _, c := range cases {
		if got := BandFor(c.nodes); got != c.want {
			t.Errorf("BandFor(%d) = %s, want %s", c.nodes, got, c.want)
		}
	}
}

func TestIDIsDeterministic(t *testing.T) {
	if got := ID(KindCurrent, "ignored"); got != "CURRENT" {
		t.Errorf("current id = %q", got)
	}
	if got := ID(KindBestSingle, "fc-a"); got != "BEST_SINGLE:fc-a" {
		t.Errorf("best single id = %q", got)
	}
	if got := ID(KindOptimizedSplit, "cd-1"); got != "OPTIMIZED_SPLIT:cd-1" {
		t.Errorf("split id = %q", got)
	}
}

func TestParseIDRoundTrips(t *testing.T) {
	for _, id := range []string{"CURRENT", "BEST_SINGLE:fc-a", "OPTIMIZED_SPLIT:cd-1"} {
		k, node, ok := ParseID(id)
		if !ok || ID(k, node) != id {
			t.Errorf("ParseID(%q) = %s %q %v", id, k, node, ok)
		}
	}
	for _, bad := range []string{"", "CURRENT:x", "BEST_SINGLE", "BEST_SINGLE:", "NOPE:fc", "OPTIMIZED_SPLIT:"} {
		if _, _, ok := ParseID(bad); ok {
			t.Errorf("ParseID(%q) accepted", bad)
		}
	}
}

func TestCoverageIsTheShareOfAdviceTheAllocationMeets(t *testing.T) {
	items := []Item{
		{Suggestions: []Suggestion{{"fc-a", "east", 10}, {"fc-b", "west", 10}}, Allocated: map[string]int{"fc-a": 30}},
		{Suggestions: []Suggestion{{"fc-b", "west", 20}}, Allocated: map[string]int{"fc-b": 5}},
	}
	bps, regions, known := Coverage(items)
	// min(30,10)=10 + 0 + min(5,20)=5 = 15 of 40 = 37.5% -> 3750
	if !known || bps != 3750 || !reflect.DeepEqual(regions, []string{"east", "west"}) {
		t.Fatalf("coverage = %d %v %v", bps, regions, known)
	}
}

func TestCoverageRoundsDownAndCapsAtFull(t *testing.T) {
	bps, _, _ := Coverage([]Item{{Suggestions: []Suggestion{{"n", "r", 3}}, Allocated: map[string]int{"n": 1}}})
	if bps != 3333 {
		t.Errorf("1/3 = %d, want 3333", bps)
	}
	bps, _, _ = Coverage([]Item{{Suggestions: []Suggestion{{"n", "r", 3}}, Allocated: map[string]int{"n": 99}}})
	if bps != 10000 {
		t.Errorf("over-allocation = %d, want 10000", bps)
	}
}

func TestAnItemWithNoSuggestionCountsInNeitherTerm(t *testing.T) {
	items := []Item{
		{Suggestions: nil, Allocated: map[string]int{"fc-a": 500}},
		{Suggestions: []Suggestion{{"fc-a", "east", 10}}, Allocated: map[string]int{"fc-a": 10}},
	}
	bps, _, known := Coverage(items)
	if !known || bps != 10000 {
		t.Fatalf("coverage = %d %v", bps, known)
	}
}

func TestNoSuggestionAtAllLeavesCoverageUnknown(t *testing.T) {
	if _, regions, known := Coverage([]Item{{Allocated: map[string]int{"fc-a": 5}}}); known || len(regions) != 0 {
		t.Fatalf("known = %v regions = %v", known, regions)
	}
	if _, _, known := Coverage(nil); known {
		t.Fatal("no items is not a coverage")
	}
}

func TestSuggestedUnitsOfNothingAreNotAdvice(t *testing.T) {
	if _, _, known := Coverage([]Item{{Suggestions: []Suggestion{{"fc-a", "east", 0}}, Allocated: map[string]int{"fc-a": 5}}}); known {
		t.Fatal("zero suggested units is no advice")
	}
}

func TestAZeroUnitSuggestionCoversNoRegion(t *testing.T) {
	_, regions, known := Coverage([]Item{
		{Suggestions: []Suggestion{{"fc-a", "east", 0}, {"fc-b", "west", 5}}, Allocated: map[string]int{"fc-a": 9, "fc-b": 9}},
	})
	if !known || !reflect.DeepEqual(regions, []string{"west"}) {
		t.Fatalf("regions = %v known = %v", regions, known)
	}
}

func TestCoveredRegionsAreTheOnesWithUnitsAtTheirNode(t *testing.T) {
	_, regions, _ := Coverage([]Item{
		{Suggestions: []Suggestion{{"fc-a", "east", 4}, {"fc-b", "west", 4}, {"fc-c", "east", 4}}, Allocated: map[string]int{"fc-c": 1}},
	})
	if !reflect.DeepEqual(regions, []string{"east"}) {
		t.Fatalf("regions = %v", regions)
	}
}

func opt(id string, bps int, known bool, dest string) Option {
	return Option{ID: id, Destination: dest, CoverageBps: bps, CoverageKnown: known}
}

func TestOrderIsCoverageDescendingThenID(t *testing.T) {
	got := []Option{opt("OPTIMIZED_SPLIT:cd", 5000, true, "cd"), opt("CURRENT", 5000, true, "x"), opt("BEST_SINGLE:fc", 9000, true, "fc")}
	Order(got)
	ids := []string{got[0].ID, got[1].ID, got[2].ID}
	if want := []string{"BEST_SINGLE:fc", "CURRENT", "OPTIMIZED_SPLIT:cd"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("order = %v", ids)
	}
}

func TestOrderPutsAnUnknownCoverageLast(t *testing.T) {
	got := []Option{opt("A", 0, false, "a"), opt("B", 0, true, "b")}
	Order(got)
	if got[0].ID != "B" {
		t.Fatalf("order = %s %s", got[0].ID, got[1].ID)
	}
}

func TestBestPicksHighestCoverageThenLowestNode(t *testing.T) {
	got, ok := Best([]Option{opt("BEST_SINGLE:fc-c", 7000, true, "fc-c"), opt("BEST_SINGLE:fc-b", 7000, true, "fc-b"), opt("BEST_SINGLE:fc-a", 6000, true, "fc-a")})
	if !ok || got.Destination != "fc-b" {
		t.Fatalf("best = %v %v", got, ok)
	}
	if _, ok := Best(nil); ok {
		t.Fatal("no candidate, no best")
	}
}

func TestBestPrefersAKnownCoverage(t *testing.T) {
	got, _ := Best([]Option{opt("A", 0, false, "fc-a"), opt("B", 0, true, "fc-b")})
	if got.Destination != "fc-b" {
		t.Fatalf("best = %v", got)
	}
}

func TestBetterNeedsAStrictlyHigherKnownCoverage(t *testing.T) {
	base := opt("CURRENT", 5000, true, "x")
	if Better(opt("c", 5000, true, "y"), base) {
		t.Error("equal is not better")
	}
	if !Better(opt("c", 5001, true, "y"), base) {
		t.Error("higher is better")
	}
	if Better(opt("c", 0, false, "y"), opt("b", 0, false, "x")) {
		t.Error("unknown against unknown is not better")
	}
	if !Better(opt("c", 10, true, "y"), opt("b", 0, false, "x")) {
		t.Error("known beats unknown")
	}
	if Better(opt("c", 0, false, "y"), base) {
		t.Error("unknown is not better than known")
	}
}
