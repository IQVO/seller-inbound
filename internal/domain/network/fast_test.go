package network

import (
	"testing"
	"time"
)

func TestProfileDeclaredFastKeepsTheNewestRevisionsVolume(t *testing.T) {
	n := Node{ID: "n"}.ProfileDeclaredFast("n", 2, nil, 5000)
	if n.FastAssortmentVolumeDm3 != 5000 || n.ProfileRevision != 2 {
		t.Fatalf("%+v", n)
	}
	if old := n.ProfileDeclaredFast("n", 1, nil, 1); old.FastAssortmentVolumeDm3 != 5000 {
		t.Fatal("an older revision must not change the volume")
	}
	if same := n.ProfileDeclaredFast("n", 2, nil, 1); same.FastAssortmentVolumeDm3 != 5000 {
		t.Fatal("the same revision must not change the volume")
	}
	if cleared := n.ProfileDeclaredFast("n", 3, nil, 0); cleared.FastAssortmentVolumeDm3 != 0 {
		t.Fatal("a newer revision without the field declares no fast volume")
	}
}

func TestProfileDeclaredLegacyDeclaresNoFastVolume(t *testing.T) {
	n := Node{ID: "n", FastAssortmentVolumeDm3: 900, ProfileRevision: 1}.ProfileDeclared("n", 2, nil)
	if n.FastAssortmentVolumeDm3 != 0 {
		t.Fatalf("%+v", n)
	}
}

func TestOrderIDOfKeepsOnlyAValidId(t *testing.T) {
	cases := map[string]string{"ord-1": "ord-1", "": "", "has space": "", "?": ""}
	for in, want := range cases {
		if got := OrderIDOf(in); got != want {
			t.Errorf("OrderIDOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLinesOfCarriesTheOrderId(t *testing.T) {
	at := time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC)
	r := DemandRelease{AssignmentID: "asg-1", GroupNo: 1, NodeID: "fc-a", ReleasedAt: at,
		Lines: []ReleaseLine{{LineNo: 1, CatalogItemID: "itm-1", Quantity: 3, OrderID: "ord-1"}, {LineNo: 2, CatalogItemID: "itm-2", Quantity: 2}}}
	lines := r.LinesOf()
	if lines[0].OrderID != "ord-1" || lines[1].OrderID != "" {
		t.Fatalf("lines = %+v", lines)
	}
}
