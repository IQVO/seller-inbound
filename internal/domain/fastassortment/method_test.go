package fastassortment_test

import (
	"reflect"
	"testing"

	fa "github.com/claudioed/seller-inbound/internal/domain/fastassortment"
)

func ids(items []fa.PickedItem) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.CatalogItemID
	}
	return out
}

// 28-day window, 7-day cover: coverUnits = ceil(units*7/28).
func sel(c []fa.Candidate, orders [][]string, volume int) fa.Selection {
	return fa.Select(fa.Input{Candidates: c, Orders: orders, VolumeDm3: volume, CoverDays: 7, WindowDays: 28})
}

func TestSelectFillsTheVolumeByScorePerFootprint(t *testing.T) {
	got := sel([]fa.Candidate{
		{CatalogItemID: "a", WindowUnits: 280, UnitVolumeDm3: 2}, // cover 70, footprint 140, ratio 0.5
		{CatalogItemID: "b", WindowUnits: 280, UnitVolumeDm3: 1}, // cover 70, footprint 70, ratio 1
		{CatalogItemID: "c", WindowUnits: 28, UnitVolumeDm3: 1},  // cover 7, footprint 7, ratio 1
	}, nil, 1000)
	if want := []string{"b", "c", "a"}; !reflect.DeepEqual(ids(got.Items), want) {
		t.Fatalf("order = %v, want %v (ratio ties go to the higher cover units: b before c)", ids(got.Items), want)
	}
}

func TestSelectTieGoesToHigherCoverUnitsThenLowerId(t *testing.T) {
	got := sel([]fa.Candidate{
		{CatalogItemID: "c", WindowUnits: 28, UnitVolumeDm3: 1},
		{CatalogItemID: "b", WindowUnits: 280, UnitVolumeDm3: 1},
		{CatalogItemID: "a", WindowUnits: 280, UnitVolumeDm3: 1},
	}, nil, 1000)
	if want := []string{"a", "b", "c"}; !reflect.DeepEqual(ids(got.Items), want) {
		t.Fatalf("order = %v, want %v", ids(got.Items), want)
	}
	for i, it := range got.Items {
		if it.Rank != i+1 {
			t.Errorf("rank[%d] = %d, want %d", i, it.Rank, i+1)
		}
	}
}

func TestSelectVolumeThatFitsExactlyIsUsedAndOneMoreUnitIsNot(t *testing.T) {
	c := []fa.Candidate{{CatalogItemID: "a", WindowUnits: 28, UnitVolumeDm3: 10}} // footprint 70
	if got := sel(c, nil, 70); len(got.Items) != 1 || got.Items[0].FootprintDm3 != 70 || got.Items[0].CoverUnits != 7 {
		t.Fatalf("exact fit = %+v", got.Items)
	}
	if got := sel(c, nil, 69); len(got.Items) != 0 {
		t.Fatalf("69 dm3 must not fit a 70 dm3 footprint, got %+v", got.Items)
	}
}

func TestSelectSkipsWhatDoesNotFitAndContinuesWithSmallerOnes(t *testing.T) {
	got := sel([]fa.Candidate{
		{CatalogItemID: "big", WindowUnits: 2800, UnitVolumeDm3: 5}, // footprint 3500, never fits
		{CatalogItemID: "small", WindowUnits: 28, UnitVolumeDm3: 1}, // footprint 7
	}, nil, 100)
	if want := []string{"small"}; !reflect.DeepEqual(ids(got.Items), want) {
		t.Fatalf("picked %v, want %v", ids(got.Items), want)
	}
}

func TestSelectRoundsCoverUnitsUp(t *testing.T) {
	got := sel([]fa.Candidate{{CatalogItemID: "a", WindowUnits: 29, UnitVolumeDm3: 1}}, nil, 100) // 29*7/28 = 7.25 -> 8
	if len(got.Items) != 1 || got.Items[0].CoverUnits != 8 {
		t.Fatalf("items = %+v, want cover 8", got.Items)
	}
}

func TestSelectWholeOrderBonusChangesThePick(t *testing.T) {
	cands := []fa.Candidate{
		{CatalogItemID: "x", WindowUnits: 28, UnitVolumeDm3: 2}, // cover 7, footprint 14
		{CatalogItemID: "y", WindowUnits: 28, UnitVolumeDm3: 2}, // cover 7, footprint 14
		{CatalogItemID: "z", WindowUnits: 28, UnitVolumeDm3: 1}, // cover 7, footprint 7
	}
	if got := ids(sel(cands, nil, 21).Items); !reflect.DeepEqual(got, []string{"z", "x"}) {
		t.Fatalf("without orders the lower id wins the tie, got %v", got)
	}
	// Orders {y,z} twice: once z is in, y completes two orders: 7 + 3*2 = 13.
	with := sel(cands, [][]string{{"y", "z"}, {"y", "z"}}, 21)
	if want := []string{"z", "y"}; !reflect.DeepEqual(ids(with.Items), want) {
		t.Fatalf("picked %v, want %v: the whole-order bonus must beat x", ids(with.Items), want)
	}
	if with.Items[1].CompletedOrders != 2 || with.Items[1].Score != 7+3*2 {
		t.Errorf("y = %+v, want completedOrders 2 and score 13", with.Items[1])
	}
	if with.Items[0].CompletedOrders != 0 || with.Items[0].Score != 7 {
		t.Errorf("z = %+v, want completedOrders 0 and score 7", with.Items[0])
	}
}

func TestSelectSingleItemOrderIsCompletedByItsItem(t *testing.T) {
	got := sel([]fa.Candidate{{CatalogItemID: "a", WindowUnits: 28, UnitVolumeDm3: 1}}, [][]string{{"a"}}, 100)
	if got.Items[0].CompletedOrders != 1 || got.Items[0].Score != 10 {
		t.Fatalf("item = %+v, want completedOrders 1 and score 10", got.Items[0])
	}
}

func TestSelectAnOrderWithAnItemOutsideTheCandidatesNeverCompletes(t *testing.T) {
	got := sel([]fa.Candidate{{CatalogItemID: "a", WindowUnits: 28, UnitVolumeDm3: 1}}, [][]string{{"a", "ghost"}}, 100)
	if got.Items[0].CompletedOrders != 0 || got.Items[0].Score != 7 {
		t.Fatalf("item = %+v", got.Items[0])
	}
}

func TestSelectCountsItemsWithoutAUnitVolumeAndLeavesThemOut(t *testing.T) {
	got := sel([]fa.Candidate{
		{CatalogItemID: "a", WindowUnits: 28, UnitVolumeDm3: 1},
		{CatalogItemID: "u1", WindowUnits: 999},
		{CatalogItemID: "u2", WindowUnits: 5},
	}, nil, 100)
	if got.UnknownVolumeItems != 2 || !reflect.DeepEqual(ids(got.Items), []string{"a"}) {
		t.Fatalf("selection = %+v", got)
	}
}

func TestSelectEmptyInputsAreAnEmptyPlan(t *testing.T) {
	if got := sel(nil, nil, 100); len(got.Items) != 0 || got.UnknownVolumeItems != 0 {
		t.Fatalf("selection = %+v", got)
	}
}

func TestSelectKeepsOnlyTheTopTwoHundredCandidatesByUnits(t *testing.T) {
	var cands []fa.Candidate
	for i := 0; i < fa.MaxCandidateItems+1; i++ {
		cands = append(cands, fa.Candidate{CatalogItemID: "i" + string(rune('A'+i/26)) + string(rune('a'+i%26)), WindowUnits: 28 + i, UnitVolumeDm3: 1})
	}
	got := sel(cands, nil, 1_000_000)
	if len(got.Items) != fa.MaxCandidateItems {
		t.Fatalf("picked %d items, want %d", len(got.Items), fa.MaxCandidateItems)
	}
	for _, it := range got.Items {
		if it.CatalogItemID == cands[0].CatalogItemID {
			t.Fatalf("the least demanded candidate %s must be cut", it.CatalogItemID)
		}
	}
}

func TestSelectComparesRatiosWithoutOverflow(t *testing.T) {
	got := sel([]fa.Candidate{
		{CatalogItemID: "huge", WindowUnits: 4_000_000_000, UnitVolumeDm3: 100000},
		{CatalogItemID: "tiny", WindowUnits: 28, UnitVolumeDm3: 1},
	}, nil, 1<<62)
	if got.Items[0].CatalogItemID != "tiny" {
		t.Fatalf("first = %s, want tiny (higher ratio)", got.Items[0].CatalogItemID)
	}
}

func TestSelectIsDeterministic(t *testing.T) {
	c := []fa.Candidate{
		{CatalogItemID: "a", WindowUnits: 100, UnitVolumeDm3: 3}, {CatalogItemID: "b", WindowUnits: 90, UnitVolumeDm3: 2},
		{CatalogItemID: "c", WindowUnits: 80, UnitVolumeDm3: 1},
	}
	o := [][]string{{"a", "b"}, {"b", "c"}}
	if a, b := sel(c, o, 60), sel(c, o, 60); !reflect.DeepEqual(a, b) {
		t.Fatalf("two runs differ: %+v vs %+v", a, b)
	}
}

func TestSelectTieOnTheRatioGoesToTheHigherCoverEvenAgainstALowerId(t *testing.T) {
	got := sel([]fa.Candidate{
		{CatalogItemID: "a", WindowUnits: 28, UnitVolumeDm3: 1},  // cover 7
		{CatalogItemID: "b", WindowUnits: 280, UnitVolumeDm3: 1}, // cover 70
	}, nil, 1000)
	if want := []string{"b", "a"}; !reflect.DeepEqual(ids(got.Items), want) {
		t.Fatalf("order = %v, want %v", ids(got.Items), want)
	}
}

func TestSelectAWorseRatioLaterInTheListNeverWins(t *testing.T) {
	got := sel([]fa.Candidate{
		{CatalogItemID: "x", WindowUnits: 280, UnitVolumeDm3: 1}, // ratio 1, the most demanded: looked at first
		{CatalogItemID: "y", WindowUnits: 28, UnitVolumeDm3: 2},  // ratio 0.5
	}, nil, 1000)
	if want := []string{"x", "y"}; !reflect.DeepEqual(ids(got.Items), want) {
		t.Fatalf("order = %v, want %v", ids(got.Items), want)
	}
}

func TestSelectCutsTheCandidatesByUnitsThenByIdAtTheLimit(t *testing.T) {
	var cands []fa.Candidate
	for i := fa.MaxCandidateItems; i >= 0; i-- { // 201 equal candidates, the highest id first
		cands = append(cands, fa.Candidate{CatalogItemID: "i" + string(rune('A'+i/26)) + string(rune('a'+i%26)), WindowUnits: 28, UnitVolumeDm3: 1})
	}
	got := sel(cands, nil, 1_000_000)
	for _, it := range got.Items {
		if it.CatalogItemID == cands[0].CatalogItemID {
			t.Fatalf("the highest id %s must be the one cut", it.CatalogItemID)
		}
	}
	if len(got.Items) != fa.MaxCandidateItems {
		t.Fatalf("picked %d, want %d", len(got.Items), fa.MaxCandidateItems)
	}
	exact := sel(cands[1:], nil, 1_000_000) // exactly 200: all stay
	if len(exact.Items) != fa.MaxCandidateItems {
		t.Fatalf("200 candidates all stay, picked %d", len(exact.Items))
	}
}
