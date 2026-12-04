// Package demandcalendar is the DemandCalendarEntry aggregate: the planner's
// DECLARED input to the demand forecast (ADR 0019): a holiday, a deal event or
// something else that lifts (or dips) the demand of one region, or of every
// region, over a range of UTC dates. An entry is retired, never deleted, and
// raises no event: it is read by the forecast job in the same database.
package demandcalendar

import (
	"errors"
	"fmt"
	"time"

	"github.com/claudioed/seller-inbound/internal/domain/forecast"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// Bounds of an entry.
const (
	MaxDays    = 31
	MinLiftBps = 1
	MaxLiftBps = 100000
)

// ID identifies an entry (entryId).
type ID string

// Kind says what the entry declares.
type Kind string

// The kinds of entry.
const (
	Holiday   Kind = "HOLIDAY"
	DealEvent Kind = "DEAL_EVENT"
	Other     Kind = "OTHER"
)

// State is the lifecycle state.
type State string

// The two states: an entry is ACTIVE until it is RETIRED.
const (
	Active  State = "ACTIVE"
	Retired State = "RETIRED"
)

// Snapshot is the persisted form. Restore validates it.
type Snapshot struct {
	ID        ID
	Kind      Kind
	RegionID  string // empty = every region
	StartDate time.Time
	EndDate   time.Time
	LiftBps   int
	State     State
	Revision  int64
	CreatedAt time.Time
	RetiredAt time.Time
}

// Entry is the aggregate root.
type Entry struct{ s Snapshot }

// NewEntry is the input of Create.
type NewEntry struct {
	ID        ID
	Kind      Kind
	RegionID  string
	StartDate time.Time
	EndDate   time.Time
	LiftBps   int
}

// Create builds an ACTIVE entry at revision 1.
func Create(in NewEntry, now time.Time) (*Entry, error) {
	s := Snapshot{ID: in.ID, Kind: in.Kind, RegionID: in.RegionID, StartDate: in.StartDate, EndDate: in.EndDate,
		LiftBps: in.LiftBps, State: Active, Revision: 1, CreatedAt: now.UTC()}
	if err := check(s); err != nil {
		return nil, shared.Invalid("demand calendar entry: %v", err)
	}
	return &Entry{s: s}, nil
}

// Restore rebuilds a persisted entry, validating every invariant.
func Restore(s Snapshot) (*Entry, error) {
	if err := check(s); err != nil {
		return nil, shared.Corrupt("demand calendar entry %q: %v", s.ID, err)
	}
	if s.Revision < 1 {
		return nil, shared.Corrupt("demand calendar entry %q: revision must be at least 1", s.ID)
	}
	return &Entry{s: s}, nil
}

func isDate(t time.Time) bool { return !t.IsZero() && t.Equal(t.UTC().Truncate(24*time.Hour)) }

// check applies the value rules as a sequence of ifs, not a tagless switch:
// gremlins under-reports the cases of a tagless switch as not covered.
func check(s Snapshot) error {
	if !shared.ValidID(string(s.ID)) {
		return errors.New("entryId is not a valid id")
	}
	if s.Kind != Holiday && s.Kind != DealEvent && s.Kind != Other {
		return errors.New("kind must be HOLIDAY, DEAL_EVENT or OTHER")
	}
	if s.RegionID != "" && !shared.ValidID(s.RegionID) {
		return errors.New("regionId is not a valid id")
	}
	if !isDate(s.StartDate) || !isDate(s.EndDate) {
		return errors.New("startDate and endDate must be UTC dates")
	}
	if s.EndDate.Before(s.StartDate) {
		return errors.New("endDate must not be before startDate")
	}
	if s.EndDate.Sub(s.StartDate) > time.Duration(MaxDays-1)*24*time.Hour {
		return fmt.Errorf("an entry spans at most %d days", MaxDays)
	}
	if s.LiftBps < MinLiftBps || s.LiftBps > MaxLiftBps {
		return fmt.Errorf("liftBps must be between %d and %d", MinLiftBps, MaxLiftBps)
	}
	return checkState(s)
}

func checkState(s Snapshot) error {
	if s.CreatedAt.IsZero() {
		return errors.New("createdAt is required")
	}
	switch s.State {
	case Active:
		if !s.RetiredAt.IsZero() {
			return errors.New("an active entry has no retiredAt")
		}
	case Retired:
		if s.RetiredAt.IsZero() {
			return errors.New("a retired entry needs retiredAt")
		}
	default:
		return errors.New("state must be ACTIVE or RETIRED")
	}
	return nil
}

// Retire moves ACTIVE to RETIRED; the forecast stops reading the entry.
func (e *Entry) Retire(now time.Time) error {
	if e.s.State != Active {
		return fmt.Errorf("%w: entry is already RETIRED", shared.ErrIllegalTransition)
	}
	e.s.State, e.s.RetiredAt = Retired, now.UTC()
	e.s.Revision++
	return nil
}

// Snapshot returns the persisted form.
func (e *Entry) Snapshot() Snapshot { return e.s }

// Lift is the entry as the forecast method reads it.
func (e *Entry) Lift() forecast.Lift {
	return forecast.Lift{RegionID: e.s.RegionID, Start: e.s.StartDate, End: e.s.EndDate, Bps: e.s.LiftBps}
}
