package usecases

import (
	"context"
	"errors"
	"sync"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/application/views"
	"github.com/claudioed/seller-inbound/internal/domain/inboundshipment"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// DefaultOverdueSweepPage is the most shipments one overdue pass looks at.
const DefaultOverdueSweepPage = 100

// OverdueSweep is the outcome of one FlagOverdueShipments pass.
type OverdueSweep struct {
	// Flagged counts the shipments flagged overdue in this pass; Skipped the
	// candidates left for a later pass (gone, raced, or failed).
	Flagged, Skipped int
}

// overdueCursor is where the next pass resumes: after the last candidate of a
// full page, from the start after a short one. A candidate that keeps failing
// therefore never holds the page against the shipments behind it.
type overdueCursor struct {
	mu    sync.Mutex
	after views.OverdueCandidate
}

// FlagOverdueShipments is the timer use case of ADR 0025: one bounded page of
// SHIPPED shipments whose expected arrival (shippedAt + ArrivalGrace) lies
// strictly before now is flagged overdue, each in its own unit of work with
// its InboundShipmentArrivalOverdue in the outbox. A flagged shipment is never
// listed again, so a re-run raises nothing new.
func (s *Service) FlagOverdueShipments(ctx context.Context) (OverdueSweep, error) {
	s.overdue.mu.Lock()
	defer s.overdue.mu.Unlock()
	now := s.d.Clock.Now().UTC()
	page, err := s.d.Shipments.ListOverdueCandidates(ctx, now.Add(-s.cfg.ArrivalGrace), s.overdue.after, s.cfg.OverdueSweepPage)
	if err != nil {
		return OverdueSweep{}, err
	}
	var (
		out  OverdueSweep
		errs []error
	)
	for _, c := range page {
		switch err := s.flagOverdue(ctx, inboundshipment.ID(c.ShipmentID)); {
		case err == nil:
			out.Flagged++
		case skippableOverdue(err):
			out.Skipped++
			s.cfg.Logger.InfoContext(ctx, "overdue sweep skipped a shipment", "shipment_id", c.ShipmentID, "reason", err.Error())
		default:
			out.Skipped++
			errs = append(errs, err)
		}
	}
	s.overdue.after = views.OverdueCandidate{}
	if len(page) >= s.cfg.OverdueSweepPage {
		s.overdue.after = page[len(page)-1]
	}
	return out, errors.Join(errs...)
}

func (s *Service) flagOverdue(ctx context.Context, id inboundshipment.ID) error {
	return s.d.UoW.Do(ctx, func(ctx context.Context) error {
		sh, err := s.d.Shipments.Get(ctx, id)
		if err != nil {
			return err
		}
		evs, err := sh.MarkArrivalOverdue(s.cfg.ArrivalGrace, s.d.Clock.Now())
		if err != nil {
			return err
		}
		if err := s.d.Shipments.Save(ctx, sh); err != nil {
			return mapSave(err)
		}
		return s.d.Outbox.Append(ctx, evs...)
	})
}

// skippableOverdue: the candidate moved on between the list and the load (a
// receipt arrived, another replica flagged it, it is gone): a normal outcome.
func skippableOverdue(err error) bool {
	return errors.Is(err, ports.ErrNotFound) || errors.Is(err, ports.ErrConcurrentUpdate) ||
		errors.Is(err, shared.ErrIllegalTransition) || errors.Is(err, inboundshipment.ErrArrivalNotOverdue)
}
