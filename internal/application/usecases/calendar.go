package usecases

import (
	"context"

	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/application/views"
	"github.com/claudioed/seller-inbound/internal/domain/demandcalendar"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

func calendarView(e *demandcalendar.Entry) views.CalendarEntry {
	s := e.Snapshot()
	return views.CalendarEntry{EntryID: string(s.ID), Kind: string(s.Kind), RegionID: s.RegionID, StartDate: s.StartDate,
		EndDate: s.EndDate, LiftBps: s.LiftBps, State: string(s.State), Revision: s.Revision, CreatedAt: s.CreatedAt, RetiredAt: s.RetiredAt}
}

// CreateCalendarEntry declares a holiday, deal event or other lift of the
// demand forecast (ADR 0019). It raises no event: the forecast job reads it.
func (s *Service) CreateCalendarEntry(ctx context.Context, in requests.CreateCalendarEntry) (views.CalendarEntry, error) {
	var out views.CalendarEntry
	err := s.atomically(ctx, func(ctx context.Context) error {
		e, err := demandcalendar.Create(demandcalendar.NewEntry{
			ID: demandcalendar.ID(s.d.IDs.NewID("dce")), Kind: demandcalendar.Kind(in.Kind), RegionID: in.RegionID,
			StartDate: in.StartDate, EndDate: in.EndDate, LiftBps: in.LiftBps,
		}, s.d.Clock.Now())
		if err != nil {
			return err
		}
		if err := s.d.Calendar.Save(ctx, e); err != nil {
			return err
		}
		out = calendarView(e)
		return nil
	})
	return out, err
}

// RetireCalendarEntry retires an entry: the forecast stops reading it.
func (s *Service) RetireCalendarEntry(ctx context.Context, entryID string) (views.CalendarEntry, error) {
	var out views.CalendarEntry
	err := s.atomically(ctx, func(ctx context.Context) error {
		e, err := s.d.Calendar.Get(ctx, demandcalendar.ID(entryID))
		if err != nil {
			return err
		}
		if err := e.Retire(s.d.Clock.Now()); err != nil {
			return err
		}
		if err := s.d.Calendar.Save(ctx, e); err != nil {
			return err
		}
		out = calendarView(e)
		return nil
	})
	return out, err
}

// ListCalendarEntries answers the entries that apply to the region (every
// entry when regionID is empty), optionally of one state.
func (s *Service) ListCalendarEntries(ctx context.Context, regionID, state string) ([]views.CalendarEntry, error) {
	st := demandcalendar.State(state)
	if st != "" && st != demandcalendar.Active && st != demandcalendar.Retired {
		return nil, shared.Invalid("state must be ACTIVE or RETIRED")
	}
	entries, err := s.d.Calendar.List(ctx, regionID, st)
	if err != nil {
		return nil, err
	}
	out := make([]views.CalendarEntry, len(entries))
	for i, e := range entries {
		out[i] = calendarView(e)
	}
	return out, nil
}
