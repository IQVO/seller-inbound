package network

import "testing"

func activeFC(t *testing.T, subtype string) Node {
	t.Helper()
	n, err := Node{}.RegisteredAs("fc-r", TypeFulfillmentCenter, subtype, OperatorVendor, "reg-east")
	if err != nil {
		t.Fatalf("registered: %v", err)
	}
	return n.Activated("fc-r")
}

// ADR 0024: a RESERVE fulfilment centre is never a placement target; every
// other subtype, the empty one and one this context has never heard of are.
func TestReserveIsNotAPlacementCandidate(t *testing.T) {
	for _, c := range []struct {
		subtype string
		want    bool
	}{{SubtypeReserve, false}, {"", true}, {"SORTABLE", true}, {"MICRO", true}, {"SOMETHING_NEW", true}, {"reserve", true}} {
		n := activeFC(t, c.subtype)
		if n.Subtype != c.subtype {
			t.Fatalf("subtype = %q, want %q", n.Subtype, c.subtype)
		}
		if got := n.IsPlacementCandidate(); got != c.want {
			t.Errorf("subtype %q candidate = %v, want %v", c.subtype, got, c.want)
		}
	}
}

// A RESERVE node still CAN receive (the design excludes it from candidate
// lists only; CanReceive is untouched).
func TestReserveStillPassesCanReceive(t *testing.T) {
	if err := activeFC(t, SubtypeReserve).CanReceive(); err != nil {
		t.Fatalf("CanReceive = %v", err)
	}
}

func TestRegisteredKeepsTheSubtypeUnlessTheReRegistrationNamesOne(t *testing.T) {
	n := activeFC(t, SubtypeReserve)
	again, err := n.Registered("fc-r", TypeFulfillmentCenter, OperatorVendor, "reg-east")
	if err != nil || again.Subtype != SubtypeReserve {
		t.Fatalf("legacy re-registration lost the subtype: %+v %v", again, err)
	}
	other, err := n.RegisteredAs("fc-r", TypeFulfillmentCenter, "SORTABLE", OperatorVendor, "reg-east")
	if err != nil || other.Subtype != "SORTABLE" {
		t.Fatalf("re-registration with a subtype = %+v %v", other, err)
	}
}
