package usecases

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/errdesc"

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

// overduePage is one of the sweep's two pages: how it lists its candidates
// and how it flags one shipment at now.
type overduePage struct {
	cursor *overdueCursor
	list   func(ctx context.Context, before time.Time, after views.OverdueCandidate, limit int) ([]views.OverdueCandidate, error)
	grace  time.Duration
	mark   func(sh *inboundshipment.Shipment, now time.Time) ([]shared.Event, error)
}

// FlagOverdueShipments is the timer use case of ADR 0025 and ADR 0026. One
// pass takes a bounded page of SHIPPED shipments whose expected arrival
// (shippedAt + ArrivalGrace) lies strictly before now, then a bounded page of
// RECEIVING shipments whose last receiving progress lies more than
// ReceiptStallGrace before now, and flags each in its own unit of work with
// its InboundShipmentArrivalOverdue in the outbox. A flagged shipment is not
// listed again (a stalled one until a receipt makes progress), so a re-run
// raises nothing new.
func (s *Service) FlagOverdueShipments(ctx context.Context) (OverdueSweep, error) {
	transit, err := s.sweepPage(ctx, overduePage{cursor: &s.overdue, list: s.d.Shipments.ListOverdueCandidates, grace: s.cfg.ArrivalGrace,
		mark: func(sh *inboundshipment.Shipment, now time.Time) ([]shared.Event, error) {
			return sh.MarkArrivalOverdue(s.cfg.ArrivalGrace, now)
		}})
	// Rows an older image moved to RECEIVING have no receipt clock: start it
	// now (a full grace from here), a bounded batch per pass (ADR 0026).
	_, clockErr := s.d.Shipments.StartReceiptClocks(ctx, s.d.Clock.Now().UTC(), s.cfg.OverdueSweepPage)
	stalled, stallErr := s.sweepPage(ctx, overduePage{cursor: &s.stalled, list: s.d.Shipments.ListStalledReceiptCandidates, grace: s.cfg.ReceiptStallGrace,
		mark: func(sh *inboundshipment.Shipment, now time.Time) ([]shared.Event, error) {
			return sh.MarkReceiptStalled(s.cfg.ReceiptStallGrace, now)
		}})
	out := OverdueSweep{Flagged: transit.Flagged + stalled.Flagged, Skipped: transit.Skipped + stalled.Skipped}
	return out, errors.Join(err, clockErr, stallErr)
}

// sweepPage flags one page. After a full page the next pass resumes after its
// last row, after a short page it starts from the beginning.
func (s *Service) sweepPage(ctx context.Context, p overduePage) (OverdueSweep, error) {
	p.cursor.mu.Lock()
	defer p.cursor.mu.Unlock()
	now := s.d.Clock.Now().UTC()
	page, err := p.list(ctx, now.Add(-p.grace), p.cursor.after, s.cfg.OverdueSweepPage)
	if err != nil {
		return OverdueSweep{}, err
	}
	var (
		out  OverdueSweep
		errs []error
	)
	for _, c := range page {
		switch err := s.flagOverdue(ctx, inboundshipment.ID(c.ShipmentID), p.mark); {
		case err == nil:
			out.Flagged++
		case skippableOverdue(err):
			out.Skipped++
			s.cfg.Logger.InfoContext(ctx, "overdue sweep skipped a shipment", "shipment_id", c.ShipmentID, "reason", errdesc.Safe(err))
		default:
			out.Skipped++
			errs = append(errs, err)
		}
	}
	p.cursor.after = views.OverdueCandidate{}
	if len(page) >= s.cfg.OverdueSweepPage {
		p.cursor.after = page[len(page)-1]
	}
	return out, errors.Join(errs...)
}

func (s *Service) flagOverdue(ctx context.Context, id inboundshipment.ID, mark func(*inboundshipment.Shipment, time.Time) ([]shared.Event, error)) error {
	return s.d.UoW.Do(ctx, func(ctx context.Context) error {
		sh, err := s.d.Shipments.Get(ctx, id)
		if err != nil {
			return err
		}
		evs, err := mark(sh, s.d.Clock.Now())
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
		errors.Is(err, shared.ErrIllegalTransition) || errors.Is(err, inboundshipment.ErrArrivalNotOverdue) ||
		errors.Is(err, inboundshipment.ErrReceiptNotStalled)
}
