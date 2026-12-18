package inboundshipment

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// DefaultReceiptStallGrace is how long a RECEIVING shipment may go without
// receiving progress before its receipt is flagged stalled, when the
// deployment sets nothing (SHIPMENT_RECEIPT_STALL_GRACE, ADR 0026).
const DefaultReceiptStallGrace = 48 * time.Hour

// ErrReceiptNotStalled: the shipment is receiving but its last progress is
// still within the stall grace.
var ErrReceiptNotStalled = errors.New("receipt not stalled")

// Phase says which part of the arrival is overdue on
// InboundShipmentArrivalOverdue (ADR 0026).
type Phase string

// The two phases of an overdue arrival: nothing has arrived (IN_TRANSIT), or
// receiving started and stopped short (RECEIVING).
const (
	PhaseInTransit Phase = "IN_TRANSIT"
	PhaseReceiving Phase = "RECEIVING"
)

// OutstandingLine is one manifest line not received in full: the eaches the
// manifest lists for the (item, gtin) and the eaches of its cartons answered
// RECEIVED so far.
type OutstandingLine struct {
	CatalogItemID     string
	GTIN              string
	ExpectedQtyEaches int
	ReceivedQtyEaches int
}

// Outstanding is what the network still waits for: the manifest cartons
// without an answer and the lines not received in full (sorted by gtin, then
// item; never nil).
type Outstanding struct {
	OpenCartons int
	Lines       []OutstandingLine
}

// MarkReceiptStalled flags a RECEIVING shipment whose last receiving progress
// (lastReceiptAt) lies more than grace before now, records the instant and
// raises InboundShipmentArrivalOverdue in phase RECEIVING with what is still
// outstanding. The state stays RECEIVING and nothing is closed: the next
// receipt that makes progress clears the flag, so the fact is raised once per
// stall (ADR 0026).
func (s *Shipment) MarkReceiptStalled(grace time.Duration, now time.Time) ([]shared.Event, error) {
	if s.state != Receiving {
		return nil, fmt.Errorf("%w: shipment is %s, only a RECEIVING shipment can stall", shared.ErrIllegalTransition, s.state)
	}
	if !s.receiptStalledAt.IsZero() {
		return nil, fmt.Errorf("%w: the receipt of the shipment is already flagged stalled", shared.ErrIllegalTransition)
	}
	if grace <= 0 {
		return nil, shared.Invalid("the receipt stall grace must be positive, got %s", grace)
	}
	now = now.UTC()
	if s.lastReceiptAt.IsZero() {
		return nil, fmt.Errorf("%w: the receipt clock has not started", ErrReceiptNotStalled)
	}
	expected := s.lastReceiptAt.Add(grace)
	if !now.After(expected) {
		return nil, fmt.Errorf("%w: next receipt expected by %s", ErrReceiptNotStalled, expected.Format(time.RFC3339))
	}
	s.receiptStalledAt = now
	s.version++
	ev := s.overdueEvent(PhaseReceiving, expected, now)
	ev.LastReceiptAt = s.lastReceiptAt
	return []shared.Event{ev}, nil
}

func (s *Shipment) overdueEvent(phase Phase, expected, now time.Time) InboundShipmentArrivalOverdue {
	return InboundShipmentArrivalOverdue{
		Header: shared.Header{Version: s.version, At: now}, ShipmentID: s.id, PlanID: s.planID,
		SellerID: s.sellerID, NodeID: s.nodeID, ShippedAt: s.shippedAt, ExpectedBy: expected,
		Phase: phase, Outstanding: s.outstanding(),
	}
}

// noteReceipt runs after a receipt was applied: progress (a manifest carton
// answered for the first time) moves lastReceiptAt and clears a stall. A
// carton the manifest does not list is no progress: it reduces nothing
// outstanding, and counting it would let repeated stray scans hide lost
// freight. A receipt on a shipment without a clock (its first receipt, or a
// row an older image wrote) starts the clock, progress or not.
func (s *Shipment) noteReceipt(answeredBefore int, at time.Time) {
	if s.answered() == answeredBefore && !s.lastReceiptAt.IsZero() {
		return
	}
	s.lastReceiptAt, s.receiptStalledAt = at, time.Time{}
}

// answered counts the manifest cartons with an answer.
func (s *Shipment) answered() int {
	n := 0
	for _, c := range s.cartons {
		if c.Receipt != "" {
			n++
		}
	}
	return n
}

type lineKey struct{ item, gtin string }

// outstanding compares the manifest lines with the eaches of the cartons
// answered RECEIVED (counted where the vendor counted, else the manifest).
func (s *Shipment) outstanding() Outstanding {
	expected := map[lineKey]int{}
	open := 0
	for _, c := range s.cartons {
		if c.Receipt == "" {
			open++
		}
		for _, ct := range c.Contents {
			expected[lineKey{ct.CatalogItemID, ct.GTIN}] += ct.QtyEaches
		}
	}
	received := map[lineKey]int{}
	itemOf := s.itemByGTIN()
	for _, c := range s.cartons {
		if c.Receipt != StatusReceived {
			continue
		}
		for _, q := range cartonQuantities(c, itemOf) {
			received[lineKey{q.item, q.gtin}] += q.qty
		}
	}
	lines := make([]OutstandingLine, 0, len(expected))
	for k, want := range expected {
		if got := received[k]; got < want {
			lines = append(lines, OutstandingLine{CatalogItemID: k.item, GTIN: k.gtin, ExpectedQtyEaches: want, ReceivedQtyEaches: got})
		}
	}
	slices.SortFunc(lines, func(a, b OutstandingLine) int {
		return cmp.Or(cmp.Compare(a.GTIN, b.GTIN), cmp.Compare(a.CatalogItemID, b.CatalogItemID))
	})
	return Outstanding{OpenCartons: open, Lines: lines}
}

// checkReceiptInstants: a RECEIVING shipment's lastReceiptAt is not before it
// shipped, and may be absent when an image before ADR 0026 wrote the row (the
// overdue sweep starts its clock); a shipment not yet receiving has none; a
// stall flag needs a RECEIVING shipment with a lastReceiptAt and is not before
// it. A closed shipment may carry a lastReceiptAt (none when it closed before
// receipts were timed); its receiptStalledAt is dropped by build, because an
// older image closes a stalled row without clearing it.
func checkReceiptInstants(s Snapshot) error {
	switch s.State {
	case Receiving:
		if !s.LastReceiptAt.IsZero() && s.LastReceiptAt.Before(s.ShippedAt) {
			return errors.New("lastReceiptAt cannot be before shippedAt")
		}
		if !s.ReceiptStalledAt.IsZero() && (s.LastReceiptAt.IsZero() || s.ReceiptStalledAt.Before(s.LastReceiptAt)) {
			return errors.New("receiptStalledAt needs a lastReceiptAt and cannot be before it")
		}
		return nil
	case Closed, ClosedWithDiscrepancy:
		return nil
	default:
		if !s.LastReceiptAt.IsZero() || !s.ReceiptStalledAt.IsZero() {
			return fmt.Errorf("a %s shipment has no receipt yet", s.State)
		}
		return nil
	}
}

// LastReceiptAt returns when receiving last made progress (zero before the
// first receipt).
func (s *Shipment) LastReceiptAt() time.Time { return s.lastReceiptAt }

// ReceiptStalledAt returns when the current stall was flagged (zero when the
// receipt is not stalled).
func (s *Shipment) ReceiptStalledAt() time.Time { return s.receiptStalledAt }
