package usecases

import (
	"context"
	"errors"
	"slices"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/domain/seller"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

const (
	evApplicationApproved = "PartnerApplicationApproved"
	// sellerLane is the partner-onboarding lane this context acts on.
	sellerLane = "SELLER"
)

// ApplyPartnerApplicationApproved is policy OnboardSellerOnApproval (ADR 0028):
// an approved application with the SELLER lane onboards the seller
// id=partnerId, name=legalName and publishes SellerOnboarded; inbox claim,
// account and outbox row commit in one unit. An approval without that lane
// does nothing. existed reports that the account was already there: it is left
// unchanged and the event counts as processed.
func (s *Service) ApplyPartnerApplicationApproved(ctx context.Context, eventID string, in requests.PartnerApplicationApproved) (existed bool, err error) {
	if len(in.Lanes) == 0 {
		return false, shared.Invalid("lanes must not be empty")
	}
	if !slices.Contains(in.Lanes, sellerLane) {
		return false, nil
	}
	err = s.consume(ctx, eventID, evApplicationApproved, func(ctx context.Context) error {
		existed = false // the unit re-runs after a lost race
		// Built before the lookup: an invalid value is refused as such and
		// never reaches the database.
		a, evs, err := seller.Onboard(seller.NewAccount{ID: seller.ID(in.PartnerID), Name: in.LegalName}, s.d.Clock.Now())
		if err != nil {
			return err
		}
		_, err = s.d.Sellers.Get(ctx, a.ID())
		if err == nil {
			existed = true
			return nil
		}
		if !errors.Is(err, ports.ErrNotFound) {
			return err
		}
		return s.saveSeller(ctx, a, evs)
	})
	return existed && err == nil, err
}
