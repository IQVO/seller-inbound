package demandcalendar_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/seller-inbound/internal/domain/demandcalendar"
	"github.com/claudioed/seller-inbound/internal/domain/forecast"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

const calendarDay = 24 * time.Hour

// calendarZone is a non-UTC zone: the instants the entry keeps must come back in UTC.
var calendarZone = time.FixedZone("UTC+5", 5*60*60)

// calendarModel is the oracle of one DemandCalendarEntry: the declared values (fixed at
// Create), the state, the revision and the retirement instant.
type calendarModel struct {
	e   *demandcalendar.Entry
	cov *modelCoverage
	now time.Time

	in        demandcalendar.NewEntry
	retired   bool
	retiredAt time.Time
	revision  int64
	createdAt time.Time
}

func (m *calendarModel) state() demandcalendar.State {
	if m.retired {
		return demandcalendar.Retired
	}
	return demandcalendar.Active
}

func (m *calendarModel) retire(t *rapid.T) {
	m.now = m.now.Add(time.Duration(rapid.IntRange(0, 7200).Draw(t, "seconds")) * time.Second)
	before := m.e.Snapshot()
	err := m.e.Retire(m.now)
	if m.retired {
		m.cov.hit("retire-refused")
		if !errors.Is(err, shared.ErrIllegalTransition) {
			t.Fatalf("retire a RETIRED entry: %v, want ErrIllegalTransition", err)
		}
		if after := m.e.Snapshot(); !reflect.DeepEqual(before, after) {
			t.Fatalf("a refused retire changed the entry\nbefore %+v\nafter  %+v", before, after)
		}
		return
	}
	m.cov.hit("retire")
	if err != nil {
		t.Fatalf("retire an ACTIVE entry: %v", err)
	}
	m.retired, m.retiredAt, m.revision = true, m.now.UTC(), m.revision+1
}

// lift observes the entry as the forecast reads it: exactly the declared region, dates and
// lift, whatever the state (the forecast job filters on the state itself).
func (m *calendarModel) lift(t *rapid.T) {
	want := forecast.Lift{RegionID: m.in.RegionID, Start: m.in.StartDate, End: m.in.EndDate, Bps: m.in.LiftBps}
	if got := m.e.Lift(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Lift() = %+v, want %+v", got, want)
	}
}

// createInvalid: Create refuses every input that breaks one documented bound and returns no
// entry. Each case is one bound just past its edge.
func (m *calendarModel) createInvalid(t *rapid.T) {
	start := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	ok := demandcalendar.NewEntry{ID: "cal-2", Kind: demandcalendar.Holiday, StartDate: start, EndDate: start, LiftBps: 1}
	bad := map[string]func(*demandcalendar.NewEntry){
		"id":         func(n *demandcalendar.NewEntry) { n.ID = "-x" },
		"kind":       func(n *demandcalendar.NewEntry) { n.Kind = "SALE" },
		"region":     func(n *demandcalendar.NewEntry) { n.RegionID = "north region" },
		"not-a-date": func(n *demandcalendar.NewEntry) { n.StartDate = start.Add(time.Hour) },
		"zero-end":   func(n *demandcalendar.NewEntry) { n.EndDate = time.Time{} },
		"local-date": func(n *demandcalendar.NewEntry) { n.EndDate = time.Date(2026, 5, 2, 0, 0, 0, 0, calendarZone) },
		"reversed":   func(n *demandcalendar.NewEntry) { n.StartDate = start.Add(calendarDay) },
		"too-long":   func(n *demandcalendar.NewEntry) { n.EndDate = start.Add(demandcalendar.MaxDays * calendarDay) },
		"lift-0":     func(n *demandcalendar.NewEntry) { n.LiftBps = demandcalendar.MinLiftBps - 1 },
		"lift-max+1": func(n *demandcalendar.NewEntry) { n.LiftBps = demandcalendar.MaxLiftBps + 1 },
	}
	names := []string{"id", "kind", "region", "not-a-date", "zero-end", "local-date", "reversed", "too-long", "lift-0", "lift-max+1"}
	name := rapid.SampledFrom(names).Draw(t, "broken")
	in := ok
	bad[name](&in)
	if e, err := demandcalendar.Create(in, m.now); !errors.Is(err, shared.ErrValidation) || e != nil {
		t.Fatalf("Create with a broken %s (%+v) = %v %v, want ErrValidation", name, in, e, err)
	}
}

// check: the entry reads exactly as the model, and its persisted form restores unchanged.
func (m *calendarModel) check(t *rapid.T) {
	want := demandcalendar.Snapshot{ID: m.in.ID, Kind: m.in.Kind, RegionID: m.in.RegionID, StartDate: m.in.StartDate,
		EndDate: m.in.EndDate, LiftBps: m.in.LiftBps, State: m.state(), Revision: m.revision, CreatedAt: m.createdAt, RetiredAt: m.retiredAt}
	snap := m.e.Snapshot()
	if !reflect.DeepEqual(snap, want) {
		t.Fatalf("snapshot %+v\nmodel    %+v", snap, want)
	}
	back, err := demandcalendar.Restore(snap)
	if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
		t.Fatalf("Restore(Snapshot()) in %s: %v", m.state(), err)
	}
}

// drawCalendarEntry draws a valid entry, edges included: 1 or 31 days, lift 1 or 100000,
// every kind, one region or every region.
func drawCalendarEntry(t *rapid.T) demandcalendar.NewEntry {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(rapid.IntRange(0, 400).Draw(t, "startDay")) * calendarDay)
	days := rapid.OneOf(rapid.IntRange(1, demandcalendar.MaxDays), rapid.SampledFrom([]int{1, demandcalendar.MaxDays})).Draw(t, "days")
	lift := rapid.OneOf(rapid.IntRange(demandcalendar.MinLiftBps, demandcalendar.MaxLiftBps),
		rapid.SampledFrom([]int{demandcalendar.MinLiftBps, demandcalendar.MaxLiftBps})).Draw(t, "liftBps")
	return demandcalendar.NewEntry{
		ID:        "cal-1",
		Kind:      rapid.SampledFrom([]demandcalendar.Kind{demandcalendar.Holiday, demandcalendar.DealEvent, demandcalendar.Other}).Draw(t, "kind"),
		RegionID:  rapid.SampledFrom([]string{"", "region-north"}).Draw(t, "region"),
		StartDate: start, EndDate: start.Add(time.Duration(days-1) * calendarDay), LiftBps: lift,
	}
}

func runCalendarModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		in := drawCalendarEntry(t)
		now := time.Date(2026, 2, 1, 10, 30, 0, 0, calendarZone)
		e, err := demandcalendar.Create(in, now)
		if err != nil {
			t.Fatalf("Create(%+v): %v", in, err)
		}
		m := &calendarModel{e: e, cov: cov, now: now, in: in, revision: 1, createdAt: now.UTC()}
		cov.repeat(t, map[string]func(*rapid.T){
			"retire": m.retire, "lift": m.lift, "createInvalid": m.createInvalid,
		}, m.check, func() string { return string(m.state()) })
	})
}

// TestDemandCalendarEntryModelProp: an entry created from any valid input (edges included)
// reads back exactly as declared, Retire moves ACTIVE to RETIRED once with the UTC instant
// and one more revision, a second Retire is ErrIllegalTransition and changes nothing, an
// input past any one bound is ErrValidation, and every state restores from its snapshot.
func TestDemandCalendarEntryModelProp(t *testing.T) { runCalendarModel(t, nil) }

// TestDemandCalendarEntryModelPropCoverage: the generator reaches RETIRED and both outcomes.
func TestDemandCalendarEntryModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runCalendarModel(t, cov)
	cov.require(t, []string{string(demandcalendar.Retired)}, "retire", "retire-refused")
}
