package inboundshipment

import (
	"errors"
	"fmt"
	"time"

	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// DefaultArrivalGrace is how long a SHIPPED shipment may stay in transit
// before its arrival is overdue, when the deployment sets nothing
// (SHIPMENT_ARRIVAL_GRACE, ADR 0025). The model carries no estimated arrival,
// so the expected arrival is always shippedAt + grace.
const DefaultArrivalGrace = 120 * time.Hour

// ErrArrivalNotOverdue: the shipment is in transit but its expected arrival
// has not passed yet.
var ErrArrivalNotOverdue = errors.New("arrival not overdue")

// ExpectedBy is the instant a shipment that shipped at shippedAt is expected
// to have arrived, given the grace.
func ExpectedBy(shippedAt time.Time, grace time.Duration) time.Time {
	return shippedAt.UTC().Add(grace)
}

// MarkArrivalOverdue flags a SHIPPED shipment whose expected arrival
// (shippedAt + grace) lies strictly before now, records the instant and raises
// InboundShipmentArrivalOverdue. The state stays SHIPPED: the goods may still
// arrive and a later receipt is accepted as before (ADR 0025). Only a SHIPPED
// shipment that is not flagged yet can be flagged, so the fact is raised once.
func (s *Shipment) MarkArrivalOverdue(grace time.Duration, now time.Time) ([]shared.Event, error) {
	if s.state != Shipped {
		return nil, fmt.Errorf("%w: shipment is %s, only a SHIPPED shipment is in transit", shared.ErrIllegalTransition, s.state)
	}
	if !s.arrivalOverdueAt.IsZero() {
		return nil, fmt.Errorf("%w: the arrival of the shipment is already overdue", shared.ErrIllegalTransition)
	}
	if grace <= 0 {
		return nil, shared.Invalid("the arrival grace must be positive, got %s", grace)
	}
	now = now.UTC()
	expected := ExpectedBy(s.shippedAt, grace)
	if !now.After(expected) {
		return nil, fmt.Errorf("%w: expected by %s", ErrArrivalNotOverdue, expected.Format(time.RFC3339))
	}
	s.arrivalOverdueAt = now
	s.version++
	ev := InboundShipmentArrivalOverdue{
		Header: shared.Header{Version: s.version, At: now}, ShipmentID: s.id, PlanID: s.planID,
		SellerID: s.sellerID, NodeID: s.nodeID, ShippedAt: s.shippedAt, ExpectedBy: expected,
	}
	return []shared.Event{ev}, nil
}

// checkArrivalOverdue: an overdue instant needs a shipment that shipped, and
// cannot be before it shipped.
func checkArrivalOverdue(s Snapshot) error {
	if s.ArrivalOverdueAt.IsZero() {
		return nil
	}
	if s.ShippedAt.IsZero() || s.ArrivalOverdueAt.Before(s.ShippedAt) {
		return errors.New("arrivalOverdueAt needs a shipment that shipped before it")
	}
	return nil
}

// ShippedAt returns when the shipment shipped (zero before SHIPPED).
func (s *Shipment) ShippedAt() time.Time { return s.shippedAt }

// ArrivalOverdueAt returns when the arrival was flagged overdue (zero when it
// never was).
func (s *Shipment) ArrivalOverdueAt() time.Time { return s.arrivalOverdueAt }
