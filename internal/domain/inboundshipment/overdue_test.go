package inboundshipment

import (
	"errors"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// shippedShipment ships at t0+1h; with a 120h grace the arrival is expected by
// t0+121h.
const grace = 120 * time.Hour

func TestMarkArrivalOverdueRaisesTheEventOnceWhenPastTheExpectedArrival(t *testing.T) {
	s, _, _, _, _ := shippedShipment(t)
	expected := at(121)
	detected := expected.Add(time.Second)
	evs, err := s.MarkArrivalOverdue(grace, detected)
	if err != nil || len(evs) != 1 {
		t.Fatalf("mark overdue: %v %v", evs, err)
	}
	checkOverdueEvent(t, evs[0], s.Version(), expected, detected)
	if s.State() != Shipped || !s.ArrivalOverdueAt().Equal(detected) || !s.ShippedAt().Equal(at(1)) {
		t.Fatalf("state %s overdueAt %v", s.State(), s.ArrivalOverdueAt())
	}
	v := s.Version()
	if _, err := s.MarkArrivalOverdue(grace, detected.Add(time.Hour)); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Fatalf("second flag: %v", err)
	}
	if s.Version() != v || !s.ArrivalOverdueAt().Equal(detected) {
		t.Fatal("a refused second flag changed the shipment")
	}
}

func TestMarkArrivalOverdueBoundaryIsStrictlyAfterTheExpectedArrival(t *testing.T) {
	for _, tc := range []struct {
		name string
		now  time.Time
		ok   bool
	}{
		{"just before", at(121).Add(-time.Nanosecond), false},
		{"at", at(121), false},
		{"just after", at(121).Add(time.Nanosecond), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, _, _, _ := shippedShipment(t)
			v := s.Version()
			evs, err := s.MarkArrivalOverdue(grace, tc.now)
			if tc.ok {
				if err != nil || len(evs) != 1 || s.Version() != v+1 {
					t.Fatalf("want flagged: %v %v", evs, err)
				}
				return
			}
			if !errors.Is(err, ErrArrivalNotOverdue) || evs != nil || s.Version() != v || !s.ArrivalOverdueAt().IsZero() {
				t.Fatalf("want not overdue: %v %v", evs, err)
			}
		})
	}
}

func TestMarkArrivalOverdueNeedsAnInTransitShipment(t *testing.T) {
	g := mustGTIN(t, "0614141000012")
	draft := newShipment(t)
	if _, err := draft.MarkArrivalOverdue(grace, at(500)); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Fatalf("draft: %v", err)
	}
	_, _ = draft.AddCarton(carton(t, 1, "item-1", g, 5), looseRules())
	_, _ = draft.Label(PlanRules{}, t0)
	if _, err := draft.MarkArrivalOverdue(grace, at(500)); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Fatalf("labelled: %v", err)
	}
	s, a, _, g1, _ := shippedShipment(t)
	if _, err := s.RecordReceipt(Receipt{NodeID: "node-1", ReceivedAt: at(2), Cartons: []ReceiptCarton{{SSCC: a, Status: StatusReceived, Items: []ReceiptItem{{GTIN: g1, QtyEaches: 12}}}}}, at(2)); err != nil {
		t.Fatal(err)
	}
	if s.State() != Receiving {
		t.Fatalf("state %s", s.State())
	}
	if _, err := s.MarkArrivalOverdue(grace, at(500)); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Fatalf("receiving: %v", err)
	}
	if _, err := s.MarkArrivalOverdue(0, at(500)); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Fatalf("receiving, zero grace: %v", err)
	}
}

func TestMarkArrivalOverdueRefusesANonPositiveGrace(t *testing.T) {
	s, _, _, _, _ := shippedShipment(t)
	for _, g := range []time.Duration{0, -time.Hour} {
		if _, err := s.MarkArrivalOverdue(g, at(500)); !errors.Is(err, shared.ErrValidation) {
			t.Fatalf("grace %v: %v", g, err)
		}
	}
}

func TestAReceiptAfterTheOverdueFlagIsStillAccepted(t *testing.T) {
	s, a, b, g1, g2 := shippedShipment(t)
	if _, err := s.MarkArrivalOverdue(grace, at(200)); err != nil {
		t.Fatal(err)
	}
	evs, err := s.RecordReceipt(Receipt{NodeID: "node-1", ReceivedAt: at(210), Cartons: []ReceiptCarton{
		{SSCC: a, Status: StatusReceived, Items: []ReceiptItem{{GTIN: g1, QtyEaches: 12}}}, {SSCC: b, Status: StatusReceived, Items: []ReceiptItem{{GTIN: g1, QtyEaches: 6}, {GTIN: g2, QtyEaches: 3}}},
	}}, at(210))
	if err != nil || s.State() != Closed {
		t.Fatalf("receipt after overdue: %v %v state %s", evs, err, s.State())
	}
	if !s.ArrivalOverdueAt().Equal(at(200)) {
		t.Fatal("the receipt erased the overdue record")
	}
	back, err := Restore(s.Snapshot())
	if err != nil || !back.ArrivalOverdueAt().Equal(at(200)) {
		t.Fatalf("restore: %v", err)
	}
}

func TestRestoreChecksTheArrivalOverdueInstant(t *testing.T) {
	s, _, _, _, _ := shippedShipment(t)
	good := s.Snapshot()
	good.ArrivalOverdueAt = at(200)
	if _, err := Restore(good); err != nil {
		t.Fatalf("valid: %v", err)
	}
	early := good
	early.ArrivalOverdueAt = at(0)
	if _, err := Restore(early); !errors.Is(err, shared.ErrInvalidSnapshot) {
		t.Fatalf("before shippedAt: %v", err)
	}
	same := good
	same.ArrivalOverdueAt = at(1)
	if _, err := Restore(same); err != nil {
		t.Fatalf("at shippedAt: %v", err)
	}
	draft := newShipment(t).Snapshot()
	draft.ArrivalOverdueAt = at(200)
	if _, err := Restore(draft); !errors.Is(err, shared.ErrInvalidSnapshot) {
		t.Fatalf("draft with overdue: %v", err)
	}
}

func checkOverdueEvent(t *testing.T, ev shared.Event, version int64, expected, detected time.Time) {
	t.Helper()
	e, ok := ev.(InboundShipmentArrivalOverdue)
	if !ok {
		t.Fatalf("event %T", ev)
	}
	if e.EventName() != "InboundShipmentArrivalOverdue" || e.Entity() != Entity || e.SubjectID() != "shp-1" {
		t.Fatalf("identity %+v", e)
	}
	if e.ShipmentID != "shp-1" || e.PlanID != "pln-1" || e.SellerID == "" || e.NodeID != "node-1" {
		t.Fatalf("ids %+v", e)
	}
	if !e.ShippedAt.Equal(at(1)) || !e.ExpectedBy.Equal(expected) || !e.OccurredAt().Equal(detected) || e.AggregateVersion() != version {
		t.Fatalf("instants %+v", e)
	}
}
