package memory

import (
	"context"
	"sort"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/domain/cover"
)

var _ ports.SellerCover = (*SellerCover)(nil)

type stockKey struct{ seller, item, node string }

type coverKey struct{ seller, item string }

// SellerCover is the in-memory ports.SellerCover (ADR 0021).
type SellerCover struct{ s *Store }

// SaveStock upserts the row unless its asOf is older than the stored one.
func (r *SellerCover) SaveStock(ctx context.Context, row cover.StockRow) error {
	defer r.s.enter(ctx)()
	k := stockKey{row.SellerID, row.CatalogItemID, row.NodeID}
	if old, ok := r.s.stock[k]; ok && row.AsOf.Before(old.AsOf) {
		return nil
	}
	row.AsOf = row.AsOf.UTC()
	r.s.stock[k] = row
	return nil
}

// StockUnits sums the seller's units of the item over nodes.
func (r *SellerCover) StockUnits(ctx context.Context, sellerID, catalogItemID string) (int64, error) {
	defer r.s.enter(ctx)()
	var sum int64
	for k, row := range r.s.stock {
		if k.seller == sellerID && k.item == catalogItemID {
			sum += int64(row.AvailableQty)
		}
	}
	return sum, nil
}

// SellerDemand sums the owned lines released in [from, to) per (seller, item).
func (r *SellerCover) SellerDemand(ctx context.Context, from, to time.Time) ([]cover.SellerDemand, error) {
	defer r.s.enter(ctx)()
	sums := map[coverKey]int64{}
	for _, lines := range r.s.demand {
		for _, l := range lines {
			if l.OwnerRef != "" && !l.ReleasedAt.Before(from) && l.ReleasedAt.Before(to) {
				sums[coverKey{l.OwnerRef, l.CatalogItemID}] += int64(l.Quantity)
			}
		}
	}
	out := make([]cover.SellerDemand, 0, len(sums))
	for k, u := range sums {
		out = append(out, cover.SellerDemand{SellerID: k.seller, CatalogItemID: k.item, Units: u})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SellerID != out[j].SellerID {
			return out[i].SellerID < out[j].SellerID
		}
		return out[i].CatalogItemID < out[j].CatalogItemID
	})
	return out, nil
}

// ReleasedUnits sums the lines released in [from, to) per item, every owner.
func (r *SellerCover) ReleasedUnits(ctx context.Context, from, to time.Time) (map[string]int64, error) {
	defer r.s.enter(ctx)()
	out := map[string]int64{}
	for _, lines := range r.s.demand {
		for _, l := range lines {
			if !l.ReleasedAt.Before(from) && l.ReleasedAt.Before(to) {
				out[l.CatalogItemID] += int64(l.Quantity)
			}
		}
	}
	return out, nil
}

// ForecastedUnits sums the stored forecast per item over the regions of the
// weeks whose Monday is in [from, to).
func (r *SellerCover) ForecastedUnits(ctx context.Context, method string, from, to time.Time) (map[string]int64, error) {
	defer r.s.enter(ctx)()
	out := map[string]int64{}
	for _, row := range r.s.forecasts {
		if row.Method == method && !row.WeekStart.Before(from) && row.WeekStart.Before(to) {
			out[row.CatalogItemID] += int64(row.ForecastUnits)
		}
	}
	return out, nil
}

// State returns the stored assessment.
func (r *SellerCover) State(ctx context.Context, sellerID, catalogItemID string) (cover.State, bool, error) {
	defer r.s.enter(ctx)()
	st, ok := r.s.coverStates[coverKey{sellerID, catalogItemID}]
	return st, ok, nil
}

// SaveState inserts or overwrites the assessment.
func (r *SellerCover) SaveState(ctx context.Context, st cover.State) error {
	defer r.s.enter(ctx)()
	st.AssessedAt = st.AssessedAt.UTC()
	r.s.coverStates[coverKey{st.SellerID, st.CatalogItemID}] = st
	return nil
}

// Counts answers the assessed and low items of a seller.
func (r *SellerCover) Counts(ctx context.Context, sellerID string) (assessed, low int, err error) {
	defer r.s.enter(ctx)()
	for k, st := range r.s.coverStates {
		if k.seller != sellerID {
			continue
		}
		assessed++
		if st.Low {
			low++
		}
	}
	return assessed, low, nil
}

// LastAssessedAt is the newest assessment instant.
func (r *SellerCover) LastAssessedAt(ctx context.Context) (time.Time, bool, error) {
	defer r.s.enter(ctx)()
	var last time.Time
	found := false
	for _, st := range r.s.coverStates {
		if !found || st.AssessedAt.After(last) {
			last, found = st.AssessedAt, true
		}
	}
	return last, found, nil
}
