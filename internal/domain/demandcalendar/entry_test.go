package demandcalendar

import (
	"errors"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

var now = time.Date(2026, 12, 4, 9, 30, 0, 0, time.UTC)

func d(m time.Month, day int) time.Time { return time.Date(2026, m, day, 0, 0, 0, 0, time.UTC) }

func valid() NewEntry {
	return NewEntry{ID: "dce-1", Kind: DealEvent, RegionID: "reg-east", StartDate: d(11, 27), EndDate: d(11, 30), LiftBps: 30000}
}

func TestCreateBuildsAnActiveEntryAtRevisionOne(t *testing.T) {
	e, err := Create(valid(), now)
	if err != nil {
		t.Fatal(err)
	}
	s := e.Snapshot()
	if s.State != Active || s.Revision != 1 || !s.CreatedAt.Equal(now) || s.Kind != DealEvent || s.LiftBps != 30000 || s.RegionID != "reg-east" {
		t.Fatalf("snapshot = %+v", s)
	}
}

func TestCreateRejectsWhatBreaksTheRules(t *testing.T) {
	cases := map[string]func(*NewEntry){
		"bad id":          func(n *NewEntry) { n.ID = "" },
		"bad kind":        func(n *NewEntry) { n.Kind = "SALE" },
		"bad region":      func(n *NewEntry) { n.RegionID = "bad id!" },
		"end before":      func(n *NewEntry) { n.EndDate = d(11, 26) },
		"32 days":         func(n *NewEntry) { n.EndDate = n.StartDate.AddDate(0, 0, 31) },
		"lift zero":       func(n *NewEntry) { n.LiftBps = 0 },
		"lift over":       func(n *NewEntry) { n.LiftBps = 100001 },
		"time of day":     func(n *NewEntry) { n.StartDate = n.StartDate.Add(time.Hour) },
		"zero start date": func(n *NewEntry) { n.StartDate = time.Time{} },
	}
	for name, mut := range cases {
		in := valid()
		mut(&in)
		if _, err := Create(in, now); !errors.Is(err, shared.ErrValidation) {
			t.Errorf("%s: err = %v, want validation", name, err)
		}
	}
}

func TestBoundsAreAccepted(t *testing.T) {
	for _, mut := range []func(*NewEntry){
		func(n *NewEntry) { n.EndDate = n.StartDate.AddDate(0, 0, 30) }, // 31 days inclusive
		func(n *NewEntry) { n.EndDate = n.StartDate },
		func(n *NewEntry) { n.LiftBps = 1 },
		func(n *NewEntry) { n.LiftBps = 100000 },
		func(n *NewEntry) { n.RegionID = "" },
	} {
		in := valid()
		mut(&in)
		if _, err := Create(in, now); err != nil {
			t.Errorf("%+v: %v", in, err)
		}
	}
}

func TestRetireMovesToRetiredAndBumpsTheRevisionOnce(t *testing.T) {
	e, _ := Create(valid(), now)
	later := now.Add(time.Hour)
	if err := e.Retire(later); err != nil {
		t.Fatal(err)
	}
	s := e.Snapshot()
	if s.State != Retired || s.Revision != 2 || !s.RetiredAt.Equal(later) {
		t.Fatalf("snapshot = %+v", s)
	}
	if err := e.Retire(later); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Fatalf("second retirement: %v, want illegal transition", err)
	}
}

func TestRestoreValidatesEveryInvariant(t *testing.T) {
	e, _ := Create(valid(), now)
	ok := e.Snapshot()
	if _, err := Restore(ok); err != nil {
		t.Fatal(err)
	}
	for name, mut := range map[string]func(*Snapshot){
		"revision":        func(s *Snapshot) { s.Revision = 0 },
		"state":           func(s *Snapshot) { s.State = "X" },
		"retired no time": func(s *Snapshot) { s.State = Retired },
		"active retired":  func(s *Snapshot) { s.RetiredAt = now },
		"created":         func(s *Snapshot) { s.CreatedAt = time.Time{} },
		"lift":            func(s *Snapshot) { s.LiftBps = 0 },
	} {
		s := ok
		mut(&s)
		if _, err := Restore(s); !errors.Is(err, shared.ErrInvalidSnapshot) {
			t.Errorf("%s: err = %v, want invalid snapshot", name, err)
		}
	}
}

func TestLiftIsWhatTheForecastMethodReads(t *testing.T) {
	e, _ := Create(valid(), now)
	l := e.Lift()
	if l.RegionID != "reg-east" || l.Bps != 30000 || !l.Start.Equal(d(11, 27)) || !l.End.Equal(d(11, 30)) {
		t.Fatalf("lift = %+v", l)
	}
}
