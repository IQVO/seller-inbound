package inboundshipment

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// stallGrace: a partial receipt recorded at t0+2h stalls after t0+50h.
const stallGrace = 48 * time.Hour

// receivingShipment is shippedShipment with carton A (12 of g1) received at
// t0+2h: carton B (6 of g1, 3 of g2) is still open.
func receivingShipment(t *testing.T) (*Shipment, string, string, string, string) {
	t.Helper()
	s, a, b, g1, g2 := shippedShipment(t)
	if _, err := s.RecordReceipt(Receipt{NodeID: "node-1", ReceivedAt: at(2), Cartons: []ReceiptCarton{
		{SSCC: a, Status: StatusReceived, Items: []ReceiptItem{{GTIN: g1, QtyEaches: 12}}},
	}}, at(2)); err != nil || s.State() != Receiving {
		t.Fatalf("partial receipt: %v state %s", err, s.State())
	}
	return s, a, b, g1, g2
}

func TestAPartialReceiptRecordsWhenReceivingLastProgressed(t *testing.T) {
	s, _, _, _, _ := receivingShipment(t)
	if !s.LastReceiptAt().Equal(at(2)) || !s.ReceiptStalledAt().IsZero() {
		t.Fatalf("lastReceiptAt %v stalledAt %v", s.LastReceiptAt(), s.ReceiptStalledAt())
	}
	shipped, _, _, _, _ := shippedShipment(t)
	if !shipped.LastReceiptAt().IsZero() {
		t.Fatal("a shipment in transit has no receipt yet")
	}
}

func TestMarkReceiptStalledRaisesTheOverdueFactOncePerStall(t *testing.T) {
	s, _, _, g1, g2 := receivingShipment(t)
	detected := at(50).Add(time.Second)
	evs, err := s.MarkReceiptStalled(stallGrace, detected)
	if err != nil || len(evs) != 1 {
		t.Fatalf("mark stalled: %v %v", evs, err)
	}
	checkStallEvent(t, evs[0], s.Version(), detected, Outstanding{OpenCartons: 1, Lines: []OutstandingLine{
		{CatalogItemID: "item-1", GTIN: g1, ExpectedQtyEaches: 18, ReceivedQtyEaches: 12},
		{CatalogItemID: "item-2", GTIN: g2, ExpectedQtyEaches: 3, ReceivedQtyEaches: 0},
	}})
	if s.State() != Receiving || !s.ReceiptStalledAt().Equal(detected) {
		t.Fatalf("state %s stalledAt %v", s.State(), s.ReceiptStalledAt())
	}
	v := s.Version()
	if _, err := s.MarkReceiptStalled(stallGrace, detected.Add(time.Hour)); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Fatalf("second flag: %v", err)
	}
	if s.Version() != v || !s.ReceiptStalledAt().Equal(detected) {
		t.Fatal("a refused second flag changed the shipment")
	}
}

func TestMarkReceiptStalledBoundaryIsStrictlyAfterTheGrace(t *testing.T) {
	for _, tc := range []struct {
		name string
		now  time.Time
		ok   bool
	}{
		{"just before", at(50).Add(-time.Nanosecond), false},
		{"at", at(50), false},
		{"just after", at(50).Add(time.Nanosecond), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, _, _, _ := receivingShipment(t)
			v := s.Version()
			evs, err := s.MarkReceiptStalled(stallGrace, tc.now)
			if tc.ok {
				if err != nil || len(evs) != 1 || s.Version() != v+1 {
					t.Fatalf("want flagged: %v %v", evs, err)
				}
				return
			}
			if !errors.Is(err, ErrReceiptNotStalled) || evs != nil || s.Version() != v || !s.ReceiptStalledAt().IsZero() {
				t.Fatalf("want not stalled: %v %v", evs, err)
			}
		})
	}
}

func TestMarkReceiptStalledNeedsAReceivingShipmentAndAPositiveGrace(t *testing.T) {
	shipped, a, b, g1, g2 := shippedShipment(t)
	if _, err := shipped.MarkReceiptStalled(stallGrace, at(500)); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Fatalf("shipped: %v", err)
	}
	if _, err := newShipment(t).MarkReceiptStalled(stallGrace, at(500)); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Fatalf("draft: %v", err)
	}
	closeAll(t, shipped, a, b, g1, g2, at(3))
	if _, err := shipped.MarkReceiptStalled(stallGrace, at(500)); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Fatalf("closed: %v", err)
	}
	for _, g := range []time.Duration{0, -time.Hour} {
		s, _, _, _, _ := receivingShipment(t)
		if _, err := s.MarkReceiptStalled(g, at(500)); !errors.Is(err, shared.ErrValidation) || !s.ReceiptStalledAt().IsZero() {
			t.Fatalf("grace %s: %v", g, err)
		}
	}
}

func TestAReceiptWithProgressClearsTheStallAndARestallFlagsAgain(t *testing.T) {
	s, a, _, g1, _ := receivingShipment(t)
	if _, err := s.MarkReceiptStalled(stallGrace, at(60)); err != nil {
		t.Fatal(err)
	}
	// A repeated answer for carton A is no progress: the stall stands.
	if _, err := s.RecordReceipt(Receipt{NodeID: "node-1", ReceivedAt: at(70), Cartons: []ReceiptCarton{
		{SSCC: a, Status: StatusReceived, Items: []ReceiptItem{{GTIN: g1, QtyEaches: 12}}},
	}}, at(70)); err != nil {
		t.Fatal(err)
	}
	if !s.ReceiptStalledAt().Equal(at(60)) || !s.LastReceiptAt().Equal(at(2)) {
		t.Fatalf("no-progress receipt: stalledAt %v last %v", s.ReceiptStalledAt(), s.LastReceiptAt())
	}
	o, oa, _, og1, _ := scannedOnlyShipment(t)
	if _, err := o.MarkReceiptStalled(stallGrace, at(60)); err != nil {
		t.Fatal(err)
	}
	// The first answer of manifest carton A is progress.
	if _, err := o.RecordReceipt(Receipt{NodeID: "node-1", ReceivedAt: at(80), Cartons: []ReceiptCarton{
		{SSCC: oa, Status: StatusReceived, Items: []ReceiptItem{{GTIN: og1, QtyEaches: 12}}},
	}}, at(80)); err != nil || o.State() != Receiving {
		t.Fatalf("progress receipt: %v state %s", err, o.State())
	}
	if !o.ReceiptStalledAt().IsZero() || !o.LastReceiptAt().Equal(at(80)) {
		t.Fatalf("progress receipt: stalledAt %v last %v", o.ReceiptStalledAt(), o.LastReceiptAt())
	}
	if _, err := o.MarkReceiptStalled(stallGrace, at(128)); !errors.Is(err, ErrReceiptNotStalled) {
		t.Fatalf("within the new grace: %v", err)
	}
	evs, err := o.MarkReceiptStalled(stallGrace, at(129))
	if err != nil || len(evs) != 1 || !evs[0].(InboundShipmentArrivalOverdue).LastReceiptAt.Equal(at(80)) {
		t.Fatalf("re-stall: %v %v", evs, err)
	}
}

// An unmanifested carton answers no manifest carton and reduces nothing
// outstanding: it neither moves the receipt clock nor clears a stall, so
// repeated stray scans cannot hide the missing freight.
func TestAnUnmanifestedCartonIsNoReceivingProgress(t *testing.T) {
	s, _, _, _, _ := receivingShipment(t)
	if _, err := s.RecordReceipt(Receipt{NodeID: "node-1", ReceivedAt: at(20), Cartons: []ReceiptCarton{
		{SSCC: mustSSCC(t, 8), Status: StatusUnexpected},
	}}, at(20)); err != nil || s.State() != Receiving || !s.LastReceiptAt().Equal(at(2)) {
		t.Fatalf("a stray scan before the stall moved the clock: %v last %v", err, s.LastReceiptAt())
	}
	if _, err := s.MarkReceiptStalled(stallGrace, at(60)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordReceipt(Receipt{NodeID: "node-1", ReceivedAt: at(80), Cartons: []ReceiptCarton{
		{SSCC: mustSSCC(t, 9), Status: StatusUnexpected},
	}}, at(80)); err != nil || s.State() != Receiving {
		t.Fatalf("stray scan: %v state %s", err, s.State())
	}
	if !s.ReceiptStalledAt().Equal(at(60)) || !s.LastReceiptAt().Equal(at(2)) {
		t.Fatalf("a stray scan cleared the stall: stalledAt %v last %v", s.ReceiptStalledAt(), s.LastReceiptAt())
	}
	if _, err := s.MarkReceiptStalled(stallGrace, at(90)); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Fatalf("still flagged once: %v", err)
	}
}

// scannedOnlyShipment is shippedShipment whose first receipt (t0+2h) records
// only a carton the manifest does not list: RECEIVING, both manifest cartons
// open, the clock started by that first receipt.
func scannedOnlyShipment(t *testing.T) (*Shipment, string, string, string, string) {
	t.Helper()
	s, a, b, g1, g2 := shippedShipment(t)
	if _, err := s.RecordReceipt(Receipt{NodeID: "node-1", ReceivedAt: at(2), Cartons: []ReceiptCarton{
		{SSCC: mustSSCC(t, 7), Status: StatusUnexpected},
	}}, at(2)); err != nil || s.State() != Receiving || !s.LastReceiptAt().Equal(at(2)) {
		t.Fatalf("first receipt: %v state %s", err, s.State())
	}
	return s, a, b, g1, g2
}

func TestClosingAStalledShipmentClearsTheStall(t *testing.T) {
	s, a, b, g1, g2 := receivingShipment(t)
	if _, err := s.MarkReceiptStalled(stallGrace, at(60)); err != nil {
		t.Fatal(err)
	}
	closeAll(t, s, a, b, g1, g2, at(90))
	if s.State() != Closed || !s.ReceiptStalledAt().IsZero() || !s.LastReceiptAt().Equal(at(90)) {
		t.Fatalf("state %s stalledAt %v last %v", s.State(), s.ReceiptStalledAt(), s.LastReceiptAt())
	}
	if _, err := Restore(s.Snapshot()); err != nil {
		t.Fatalf("restore: %v", err)
	}
}

func TestAReceiptWithoutProgressFromTransitStillStartsTheClock(t *testing.T) {
	s, _, _, _, _ := shippedShipment(t)
	if _, err := s.RecordReceipt(Receipt{NodeID: "node-1", ReceivedAt: at(5), Cartons: []ReceiptCarton{
		{SSCC: mustSSCC(t, 9), Status: StatusMissing},
	}}, at(5)); err != nil || s.State() != Receiving {
		t.Fatalf("receipt: %v state %s", err, s.State())
	}
	if !s.LastReceiptAt().Equal(at(5)) {
		t.Fatalf("lastReceiptAt %v", s.LastReceiptAt())
	}
}

func TestTheInTransitFactNamesItsPhaseAndTheWholeManifestAsOutstanding(t *testing.T) {
	s, _, _, g1, g2 := shippedShipment(t)
	evs, err := s.MarkArrivalOverdue(grace, at(200))
	if err != nil {
		t.Fatal(err)
	}
	e := evs[0].(InboundShipmentArrivalOverdue)
	want := Outstanding{OpenCartons: 2, Lines: []OutstandingLine{
		{CatalogItemID: "item-1", GTIN: g1, ExpectedQtyEaches: 18},
		{CatalogItemID: "item-2", GTIN: g2, ExpectedQtyEaches: 3},
	}}
	if e.Phase != PhaseInTransit || !e.LastReceiptAt.IsZero() || !reflect.DeepEqual(e.Outstanding, want) {
		t.Fatalf("event %+v", e)
	}
}

func TestOutstandingCountsOnlyCartonsReceivedAndOmitsCompleteLines(t *testing.T) {
	s, a, b, g1, g2 := shippedShipment(t)
	if _, err := s.RecordReceipt(Receipt{NodeID: "node-1", ReceivedAt: at(2), Cartons: []ReceiptCarton{
		{SSCC: b, Status: StatusDamaged, Items: []ReceiptItem{{GTIN: g1, QtyEaches: 6}, {GTIN: g2, QtyEaches: 3}}},
	}}, at(2)); err != nil {
		t.Fatal(err)
	}
	_ = a
	got := s.outstanding()
	want := Outstanding{OpenCartons: 1, Lines: []OutstandingLine{
		{CatalogItemID: "item-1", GTIN: g1, ExpectedQtyEaches: 18},
		{CatalogItemID: "item-2", GTIN: g2, ExpectedQtyEaches: 3},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("damaged carton counted: %+v", got)
	}
	r, _, _, h1, _ := receivingShipment(t)
	if _, err := r.RecordReceipt(Receipt{NodeID: "node-1", ReceivedAt: at(3), Cartons: []ReceiptCarton{
		{SSCC: mustSSCC(t, 2), Status: StatusReceived, Items: []ReceiptItem{{GTIN: h1, QtyEaches: 6}}},
	}}, at(3)); err != nil || r.State() != ClosedWithDiscrepancy {
		t.Fatalf("close short: %v %s", err, r.State())
	}
	if got := r.outstanding(); got.OpenCartons != 0 || len(got.Lines) != 1 || got.Lines[0].GTIN == h1 {
		t.Fatalf("complete line kept: %+v", got)
	}
}

func TestRestoreChecksTheReceiptInstants(t *testing.T) {
	s, _, _, _, _ := receivingShipment(t)
	good := s.Snapshot()
	good.ReceiptStalledAt = at(60)
	if _, err := Restore(good); err != nil {
		t.Fatalf("valid: %v", err)
	}
	same := good
	same.ReceiptStalledAt = at(2)
	if _, err := Restore(same); err != nil {
		t.Fatalf("stalled at the last receipt: %v", err)
	}
	for name, mut := range map[string]func(*Snapshot){
		"stalled before the last receipt": func(s *Snapshot) { s.ReceiptStalledAt = at(1) },
		"stalled without a last receipt":  func(s *Snapshot) { s.LastReceiptAt = time.Time{} },
		"last receipt before shipping":    func(s *Snapshot) { s.LastReceiptAt, s.ReceiptStalledAt = at(0), time.Time{} },
	} {
		bad := good
		mut(&bad)
		if _, err := Restore(bad); !errors.Is(err, shared.ErrInvalidSnapshot) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	shipped, _, _, _, _ := shippedShipment(t)
	for name, mut := range map[string]func(*Snapshot){
		"in transit with a receipt": func(s *Snapshot) { s.LastReceiptAt = at(2) },
		"in transit and stalled":    func(s *Snapshot) { s.ReceiptStalledAt = at(2) },
	} {
		bad := shipped.Snapshot()
		mut(&bad)
		if _, err := Restore(bad); !errors.Is(err, shared.ErrInvalidSnapshot) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	legacy := closedSnapshot(t)
	legacy.LastReceiptAt = time.Time{}
	if _, err := Restore(legacy); err != nil {
		t.Fatalf("closed before receipts were timed: %v", err)
	}
}

// An image before ADR 0026 writes neither receipt instant: its RECEIVING row
// has no lastReceiptAt, and its closing write of a stalled row keeps
// receiptStalledAt. Both load; a closed shipment is never stalled.
func TestRestoreAcceptsWhatAnOlderImageWrites(t *testing.T) {
	s, _, _, _, _ := receivingShipment(t)
	untimed := s.Snapshot()
	untimed.LastReceiptAt = time.Time{}
	got, err := Restore(untimed)
	if err != nil || !got.LastReceiptAt().IsZero() || got.State() != Receiving {
		t.Fatalf("receiving without a last receipt: %v", err)
	}
	for _, closedAs := range []func(*testing.T) Snapshot{closedSnapshot, closedWithDiscrepancySnapshot} {
		for _, stalledAt := range []func(Snapshot) time.Time{
			func(c Snapshot) time.Time { return c.LastReceiptAt },
			func(Snapshot) time.Time { return at(0) },
		} {
			closed := closedAs(t)
			closed.ReceiptStalledAt = stalledAt(closed)
			got, err = Restore(closed)
			if err != nil || !got.ReceiptStalledAt().IsZero() || !got.Snapshot().ReceiptStalledAt.IsZero() {
				t.Fatalf("%s and stalled: %v", closed.State, err)
			}
		}
	}
}

// closedWithDiscrepancySnapshot is shippedShipment closed at t0+3h with
// carton B damaged: CLOSED_WITH_DISCREPANCY.
func closedWithDiscrepancySnapshot(t *testing.T) Snapshot {
	t.Helper()
	s, a, b, g1, _ := shippedShipment(t)
	if _, err := s.RecordReceipt(Receipt{NodeID: "node-1", ReceivedAt: at(3), Cartons: []ReceiptCarton{
		{SSCC: a, Status: StatusReceived, Items: []ReceiptItem{{GTIN: g1, QtyEaches: 12}}},
		{SSCC: b, Status: StatusDamaged},
	}}, at(3)); err != nil || s.State() != ClosedWithDiscrepancy || !s.Snapshot().Discrepant {
		t.Fatalf("close with a discrepancy: %v state %s", err, s.State())
	}
	return s.Snapshot()
}

// A RECEIVING shipment without a lastReceiptAt is never stalled (its clock has
// not started); its next receipt starts the clock, progress or not.
func TestAnUntimedReceivingShipmentIsNotStalledUntilItsClockStarts(t *testing.T) {
	s, a, _, g1, _ := receivingShipment(t)
	untimed := s.Snapshot()
	untimed.LastReceiptAt = time.Time{}
	r, err := Restore(untimed)
	if err != nil {
		t.Fatal(err)
	}
	v := r.Version()
	if _, err := r.MarkReceiptStalled(stallGrace, at(5000)); !errors.Is(err, ErrReceiptNotStalled) || r.Version() != v || !r.ReceiptStalledAt().IsZero() {
		t.Fatalf("untimed: %v", err)
	}
	if _, err := r.RecordReceipt(Receipt{NodeID: "node-1", ReceivedAt: at(70), Cartons: []ReceiptCarton{
		{SSCC: a, Status: StatusReceived, Items: []ReceiptItem{{GTIN: g1, QtyEaches: 12}}},
	}}, at(70)); err != nil || !r.LastReceiptAt().Equal(at(70)) {
		t.Fatalf("a repeated answer starts the clock: %v %v", err, r.LastReceiptAt())
	}
}

func closedSnapshot(t *testing.T) Snapshot {
	t.Helper()
	s, a, b, g1, g2 := shippedShipment(t)
	closeAll(t, s, a, b, g1, g2, at(3))
	return s.Snapshot()
}

func closeAll(t *testing.T, s *Shipment, a, b, g1, g2 string, when time.Time) {
	t.Helper()
	if _, err := s.RecordReceipt(Receipt{NodeID: "node-1", ReceivedAt: when, Cartons: []ReceiptCarton{
		{SSCC: a, Status: StatusReceived, Items: []ReceiptItem{{GTIN: g1, QtyEaches: 12}}},
		{SSCC: b, Status: StatusReceived, Items: []ReceiptItem{{GTIN: g1, QtyEaches: 6}, {GTIN: g2, QtyEaches: 3}}},
	}}, when); err != nil {
		t.Fatal(err)
	}
}

func checkStallEvent(t *testing.T, ev shared.Event, version int64, detected time.Time, want Outstanding) {
	t.Helper()
	e, ok := ev.(InboundShipmentArrivalOverdue)
	if !ok {
		t.Fatalf("event %T", ev)
	}
	if e.Phase != PhaseReceiving || !e.LastReceiptAt.Equal(at(2)) || !e.ExpectedBy.Equal(at(50)) || !e.ShippedAt.Equal(at(1)) ||
		!e.OccurredAt().Equal(detected) || e.AggregateVersion() != version || e.ShipmentID != "shp-1" || e.NodeID != "node-1" {
		t.Fatalf("event %+v", e)
	}
	if !reflect.DeepEqual(e.Outstanding, want) {
		t.Fatalf("outstanding %+v, want %+v", e.Outstanding, want)
	}
}
