package usecases

import (
	"context"
	"errors"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/application/views"
	"github.com/claudioed/seller-inbound/internal/domain/cover"
	"github.com/claudioed/seller-inbound/internal/domain/forecast"
	"github.com/claudioed/seller-inbound/internal/domain/seller"
)

// recordSellerStock keeps the owner-scoped stock of ADR 0021: a
// ListingAvailabilityChanged whose ownerRef is a seller this context knows.
// Operator stock (no owner) and an owner that is not a known seller are not
// seller stock: they are left out without an error, the placement view above
// already took the event as before. The inputs are recorded whatever the
// COVER_ENABLED switch says, so switching it on starts from warm data.
func (s *Service) recordSellerStock(ctx context.Context, in requests.ListingAvailabilityChanged) error {
	if s.d.Cover == nil || in.OwnerRef == "" {
		return nil
	}
	if _, err := s.d.Sellers.Get(ctx, seller.ID(in.OwnerRef)); err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return nil
		}
		return err
	}
	row := cover.StockRow{SellerID: in.OwnerRef, CatalogItemID: in.CatalogItemID, NodeID: in.NodeID, AvailableQty: in.AvailableQty, AsOf: in.AsOf}
	if err := row.Validate(); err != nil {
		return err
	}
	return s.d.Cover.SaveStock(ctx, row)
}

// coverCounts answers the scorecard's cover measure: zero when the switch is
// off, so the legacy answer does not move.
func (s *Service) coverCounts(ctx context.Context, sellerID string) (assessed, low int, err error) {
	if !s.cfg.CoverEnabled || s.d.Cover == nil {
		return 0, 0, nil
	}
	return s.d.Cover.Counts(ctx, sellerID)
}

const fourWeeks = 4 * weekDays * 24 * time.Hour

// RefreshCover is one pass of the days-of-supply job (ADR 0021): at most one
// per UTC day, and none unless COVER_ENABLED. It reassesses every (seller,
// item) with demand over the last 28 days and, on the first assessment or any
// change of `low`, appends SellerItemCoverChanged in the same transaction as
// the state.
func (s *Service) RefreshCover(ctx context.Context) (views.CoverRefresh, error) {
	if !s.cfg.CoverEnabled || s.d.Cover == nil {
		return views.CoverRefresh{Skipped: true}, nil
	}
	now := s.d.Clock.Now().UTC()
	last, ok, err := s.d.Cover.LastAssessedAt(ctx)
	if err != nil {
		return views.CoverRefresh{}, err
	}
	if ok && last.UTC().Truncate(24*time.Hour).Equal(now.Truncate(24*time.Hour)) {
		return views.CoverRefresh{Skipped: true}, nil
	}
	demand, err := s.d.Cover.SellerDemand(ctx, now.AddDate(0, 0, -cover.BackDays), now)
	if err != nil {
		return views.CoverRefresh{}, err
	}
	released, err := s.d.Cover.ReleasedUnits(ctx, now.Add(-fourWeeks), now)
	if err != nil {
		return views.CoverRefresh{}, err
	}
	cw := forecast.WeekStart(now)
	forecasted, err := s.d.Cover.ForecastedUnits(ctx, forecast.Method, cw, cw.Add(fourWeeks))
	if err != nil {
		return views.CoverRefresh{}, err
	}
	threshold := cover.NormalizeThreshold(s.cfg.LowCoverDays)
	var out views.CoverRefresh
	for _, d := range demand {
		stock, err := s.d.Cover.StockUnits(ctx, d.SellerID, d.CatalogItemID)
		if err != nil {
			return out, err
		}
		res := cover.Assess(cover.Input{SellerUnits28: d.Units, StockUnits: stock,
			ForecastUnits4w: forecasted[d.CatalogItemID], ReleasedUnits4w: released[d.CatalogItemID]}, threshold)
		changed, err := s.saveCover(ctx, d, res, threshold, now)
		if err != nil {
			return out, err
		}
		out.Assessed++
		if changed {
			out.Changed++
		}
	}
	return out, nil
}

// saveCover stores one assessment and, when `low` is new or changed, appends
// its event in the same unit of work.
func (s *Service) saveCover(ctx context.Context, d cover.SellerDemand, res cover.Result, threshold int, now time.Time) (bool, error) {
	changed := false
	err := s.atomically(ctx, func(ctx context.Context) error {
		old, known, err := s.d.Cover.State(ctx, d.SellerID, d.CatalogItemID)
		if err != nil {
			return err
		}
		st := cover.State{SellerID: d.SellerID, CatalogItemID: d.CatalogItemID, Low: res.Low, CoverBackDays: res.CoverBackDays,
			CoverFwdDays: res.CoverFwdDays, ForwardBasis: res.ForwardBasis, AssessedAt: now}
		if err := s.d.Cover.SaveState(ctx, st); err != nil {
			return err
		}
		changed = !known || old.Low != res.Low
		if !changed {
			return nil
		}
		return s.d.Outbox.Append(ctx, cover.NewChanged(st, threshold))
	})
	return changed, err
}
