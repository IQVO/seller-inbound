package usecases_test

import (
	"context"
	"errors"
	"testing"

	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/domain/seller"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

func approved(partnerID, name string, lanes ...string) requests.PartnerApplicationApproved {
	return requests.PartnerApplicationApproved{PartnerID: partnerID, LegalName: name, Lanes: lanes}
}

func TestApprovedSellerApplicationOnboardsTheSeller(t *testing.T) {
	for name, lanes := range map[string][]string{"seller only": {"SELLER"}, "both lanes": {"VENDOR", "SELLER"}} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			ctx := context.Background()
			existed, err := e.svc.ApplyPartnerApplicationApproved(ctx, "ev-1", approved("P-1", "Acme Goods", lanes...))
			if err != nil || existed {
				t.Fatalf("existed=%v err=%v", existed, err)
			}
			a, err := e.store.Sellers().Get(ctx, "P-1")
			if err != nil || a.Name() != "Acme Goods" || a.State() != seller.Active {
				t.Fatalf("account = %+v %v", a, err)
			}
			evs := e.store.Outbox().Events()
			if len(evs) != 1 || evs[0].EventName() != "SellerOnboarded" {
				t.Fatalf("outbox = %v", evs)
			}
			if c := e.store.Counts(); c.Inbox != 1 || c.Sellers != 1 {
				t.Fatalf("counts = %+v", c)
			}
		})
	}
}

func TestApprovalWithoutTheSellerLaneDoesNothing(t *testing.T) {
	e := newEnv(t)
	before := e.store.Counts()
	existed, err := e.svc.ApplyPartnerApplicationApproved(context.Background(), "ev-1", approved("P-1", "Acme Goods", "VENDOR"))
	if err != nil || existed || e.store.Counts() != before {
		t.Fatalf("existed=%v err=%v counts=%+v", existed, err, e.store.Counts())
	}
}

func TestRedeliveredApprovalIsAppliedOnce(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	in := approved("P-1", "Acme Goods", "SELLER")
	if _, err := e.svc.ApplyPartnerApplicationApproved(ctx, "ev-1", in); err != nil {
		t.Fatal(err)
	}
	after := e.store.Counts()
	existed, err := e.svc.ApplyPartnerApplicationApproved(ctx, "ev-1", in)
	if err != nil || existed || e.store.Counts() != after {
		t.Fatalf("existed=%v err=%v counts=%+v want %+v", existed, err, e.store.Counts(), after)
	}
}

func TestApprovalForAnExistingAccountLeavesItUnchanged(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if _, err := e.svc.OnboardSeller(ctx, requests.OnboardSeller{SellerID: "P-1", Name: "First Name"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SuspendSeller(ctx, requests.SuspendSeller{SellerID: "P-1"}); err != nil {
		t.Fatal(err)
	}
	before := e.store.Counts()
	existed, err := e.svc.ApplyPartnerApplicationApproved(ctx, "ev-1", approved("P-1", "Other Name", "SELLER"))
	if err != nil || !existed {
		t.Fatalf("existed=%v err=%v", existed, err)
	}
	a, err := e.store.Sellers().Get(ctx, "P-1")
	if err != nil || a.Name() != "First Name" || a.State() != seller.Suspended {
		t.Fatalf("account = %+v %v", a, err)
	}
	// The message is processed (claimed); nothing else moved.
	before.Inbox++
	if e.store.Counts() != before {
		t.Fatalf("counts = %+v, want %+v", e.store.Counts(), before)
	}
}

func TestInvalidApprovalIsAValidationFailureThatStoresNothing(t *testing.T) {
	for name, in := range map[string]requests.PartnerApplicationApproved{
		"no lanes":         approved("P-1", "Acme Goods"),
		"empty partner id": approved("", "Acme Goods", "SELLER"),
		"bad partner id":   approved("not valid", "Acme Goods", "SELLER"),
		"blank name":       approved("P-1", " ", "SELLER"),
		"control in name":  approved("P-1", "Acme\x00Goods", "SELLER"),
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			before := e.store.Counts()
			_, err := e.svc.ApplyPartnerApplicationApproved(context.Background(), "ev-1", in)
			if !errors.Is(err, shared.ErrValidation) {
				t.Fatalf("err = %v, want a validation failure", err)
			}
			if e.store.Counts() != before {
				t.Fatalf("counts = %+v", e.store.Counts())
			}
		})
	}
}
