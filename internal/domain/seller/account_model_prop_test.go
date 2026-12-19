package seller_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/seller-inbound/internal/domain/seller"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// sellerReason is a suspension reason and whether the documented rule accepts it: empty
// (no reason) or trimmed, non-blank, without control characters and at most 200 characters.
// The table is written out by hand so the model never calls the aggregate's validation.
type sellerReason struct {
	raw string
	ok  bool
}

var sellerReasons = []sellerReason{
	{"", true}, {"unpaid invoices", true}, {"x", true}, {strings.Repeat("r", seller.MaxReason), true},
	{strings.Repeat("r", seller.MaxReason+1), false}, {" padded", false}, {"padded ", false}, {"   ", false}, {"bell\x07", false},
}

// sellerModel is the oracle of one SellerAccount: the state, the suspension record, the
// version and the instants, kept as plain fields.
type sellerModel struct {
	a   *seller.Account
	cov *modelCoverage
	now time.Time

	suspended   bool
	reason      string
	suspendedAt time.Time
	version     int64
	onboardedAt time.Time
}

// sellerZone is a non-UTC zone: every instant the aggregate keeps must come back in UTC.
var sellerZone = time.FixedZone("UTC-3", -3*60*60)

func (m *sellerModel) tick(t *rapid.T) time.Time {
	m.now = m.now.Add(time.Duration(rapid.IntRange(0, 3600).Draw(t, "seconds")) * time.Second)
	return m.now
}

func (m *sellerModel) state() seller.State {
	if m.suspended {
		return seller.Suspended
	}
	return seller.Active
}

// unchanged asserts a refused or no-op command raised nothing and changed nothing.
func (m *sellerModel) unchanged(t *rapid.T, what string, before seller.Snapshot, evs []shared.Event) {
	if len(evs) != 0 {
		t.Fatalf("%s raised %d events, want none", what, len(evs))
	}
	if after := m.a.Snapshot(); !reflect.DeepEqual(before, after) {
		t.Fatalf("%s changed the account\nbefore %+v\nafter  %+v", what, before, after)
	}
}

// header checks the envelope every event carries: the version after the change, the UTC
// instant, the aggregate id as subject and the seller entity.
func (m *sellerModel) header(t *rapid.T, e shared.Event, name string, at time.Time) {
	if e.EventName() != name || e.Entity() != seller.Entity || e.SubjectID() != "seller-1" ||
		e.AggregateVersion() != m.version || !e.OccurredAt().Equal(at) || e.OccurredAt().Location() != time.UTC {
		t.Fatalf("event %s/%s subject %s v%d at %v, want %s/seller seller-1 v%d at %v UTC",
			e.EventName(), e.Entity(), e.SubjectID(), e.AggregateVersion(), e.OccurredAt(), name, m.version, at)
	}
}

func (m *sellerModel) suspend(t *rapid.T) {
	r := rapid.SampledFrom(sellerReasons).Draw(t, "reason")
	before, now := m.a.Snapshot(), m.tick(t)
	evs, err := m.a.Suspend(r.raw, now)
	switch {
	case m.suspended: // already in effect: a no-op whatever the reason (ADR 0002, A3)
		m.cov.hit("suspend-noop")
		if err != nil {
			t.Fatalf("suspend a suspended seller: %v, want a no-op", err)
		}
		m.unchanged(t, "suspend-noop", before, evs)
	case !r.ok:
		m.cov.hit("suspend-refused")
		if !errors.Is(err, shared.ErrValidation) {
			t.Fatalf("suspend(%q): %v, want ErrValidation", r.raw, err)
		}
		m.unchanged(t, "suspend-refused", before, evs)
	default:
		m.cov.hit("suspend")
		if err != nil || len(evs) != 1 {
			t.Fatalf("suspend(%q): %v %v", r.raw, evs, err)
		}
		m.suspended, m.reason, m.suspendedAt, m.version = true, r.raw, now.UTC(), m.version+1
		m.header(t, evs[0], "SellerSuspended", now)
		if e, ok := evs[0].(seller.SellerSuspended); !ok || e.SellerID != "seller-1" || e.Reason != r.raw {
			t.Fatalf("suspend event %+v, want reason %q", evs[0], r.raw)
		}
	}
}

func (m *sellerModel) reinstate(t *rapid.T) {
	before, now := m.a.Snapshot(), m.tick(t)
	evs, err := m.a.Reinstate(now)
	if !m.suspended {
		m.cov.hit("reinstate-noop")
		if err != nil {
			t.Fatalf("reinstate an active seller: %v, want a no-op", err)
		}
		m.unchanged(t, "reinstate-noop", before, evs)
		return
	}
	m.cov.hit("reinstate")
	if err != nil || len(evs) != 1 {
		t.Fatalf("reinstate: %v %v", evs, err)
	}
	m.suspended, m.reason, m.suspendedAt, m.version = false, "", time.Time{}, m.version+1
	m.header(t, evs[0], "SellerReinstated", now)
	if e, ok := evs[0].(seller.SellerReinstated); !ok || e.SellerID != "seller-1" {
		t.Fatalf("reinstate event %+v", evs[0])
	}
}

func (m *sellerModel) ensureActive(t *rapid.T) {
	before := m.a.Snapshot()
	err := m.a.EnsureActive()
	if m.suspended != errors.Is(err, seller.ErrSellerSuspended) || (!m.suspended && err != nil) {
		t.Fatalf("EnsureActive = %v while suspended=%v", err, m.suspended)
	}
	m.unchanged(t, "ensure-active", before, nil)
}

// onboardInvalid: Onboard refuses an id that is not an owner reference or a name that is
// blank, padded or longer than 120 characters, and returns no account and no event.
func (m *sellerModel) onboardInvalid(t *rapid.T) {
	in := rapid.SampledFrom([]seller.NewAccount{
		{ID: "", Name: "Acme"}, {ID: "bad id", Name: "Acme"}, {ID: "seller:1", Name: "Acme"},
		{ID: seller.ID(strings.Repeat("s", shared.MaxID+1)), Name: "Acme"},
		{ID: "seller-2", Name: ""}, {ID: "seller-2", Name: " Acme"}, {ID: "seller-2", Name: strings.Repeat("n", seller.MaxName+1)},
	}).Draw(t, "invalid")
	a, evs, err := seller.Onboard(in, m.now)
	if !errors.Is(err, shared.ErrValidation) || a != nil || len(evs) != 0 {
		t.Fatalf("Onboard(%+v) = %v %v %v, want ErrValidation and nothing else", in, a, evs, err)
	}
}

// check is the invariant: the account reads exactly as the model, and its persisted form
// restores to the same account.
func (m *sellerModel) check(t *rapid.T) {
	a := m.a
	if a.ID() != "seller-1" || a.OwnerRef() != "seller-1" || a.Name() != "Acme Ltd" || a.State() != m.state() || a.Version() != m.version {
		t.Fatalf("account %s/%s/%q %s v%d, model %s v%d", a.ID(), a.OwnerRef(), a.Name(), a.State(), a.Version(), m.state(), m.version)
	}
	want := seller.Snapshot{ID: "seller-1", Name: "Acme Ltd", State: m.state(), OnboardedAt: m.onboardedAt,
		SuspendedAt: m.suspendedAt, SuspendReason: m.reason, Version: m.version}
	snap := a.Snapshot()
	if !reflect.DeepEqual(snap, want) {
		t.Fatalf("snapshot %+v\nmodel    %+v", snap, want)
	}
	back, err := seller.Restore(snap)
	if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
		t.Fatalf("Restore(Snapshot()) in %s: %v", m.state(), err)
	}
}

func runSellerModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		start := time.Date(2026, 3, 1, 9, 0, 0, 0, sellerZone)
		a, evs, err := seller.Onboard(seller.NewAccount{ID: "seller-1", Name: "Acme Ltd"}, start)
		if err != nil || len(evs) != 1 {
			t.Fatalf("onboard: %v %v", evs, err)
		}
		m := &sellerModel{a: a, cov: cov, now: start, version: 1, onboardedAt: start.UTC()}
		m.header(t, evs[0], "SellerOnboarded", start)
		if e, ok := evs[0].(seller.SellerOnboarded); !ok || e.SellerID != "seller-1" || e.Name != "Acme Ltd" {
			t.Fatalf("onboard event %+v", evs[0])
		}
		cov.repeat(t, map[string]func(*rapid.T){
			"suspend": m.suspend, "reinstate": m.reinstate, "ensureActive": m.ensureActive, "onboardInvalid": m.onboardInvalid,
		}, m.check, func() string { return string(m.state()) })
	})
}

// TestSellerAccountModelProp: random Suspend / Reinstate / EnsureActive sequences (with
// invalid reasons and repeated commands) keep the account equal to its model: a refused
// command answers ErrValidation, a command already in effect is a silent no-op, an accepted
// one raises exactly one event carrying the new version, the UTC instant and the seller id,
// and every reachable state restores from its snapshot.
func TestSellerAccountModelProp(t *testing.T) { runSellerModel(t, nil) }

// TestSellerAccountModelPropCoverage: the generator reaches SUSPENDED and every outcome.
func TestSellerAccountModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runSellerModel(t, cov)
	cov.require(t, []string{string(seller.Suspended)},
		"suspend", "suspend-noop", "suspend-refused", "reinstate", "reinstate-noop")
}
