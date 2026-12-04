package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/domain/cover"
)

// SellerCoverRepo is the Postgres ports.SellerCover (ADR 0021).
type SellerCoverRepo struct{ pool *pgxpool.Pool }

// NewSellerCoverRepo constructs a SellerCoverRepo over pool.
func NewSellerCoverRepo(pool *pgxpool.Pool) *SellerCoverRepo { return &SellerCoverRepo{pool: pool} }

var _ ports.SellerCover = (*SellerCoverRepo)(nil)

// SaveStock upserts the row unless its asOf is older than the stored one.
func (r *SellerCoverRepo) SaveStock(ctx context.Context, row cover.StockRow) error {
	_, err := queryFor(ctx, r.pool).Exec(ctx, `
		INSERT INTO seller_stock_view (seller_id, catalog_item_id, node_id, available_qty, as_of)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (seller_id, catalog_item_id, node_id) DO UPDATE
		SET available_qty = EXCLUDED.available_qty, as_of = EXCLUDED.as_of
		WHERE seller_stock_view.as_of <= EXCLUDED.as_of`,
		row.SellerID, row.CatalogItemID, row.NodeID, row.AvailableQty, row.AsOf)
	return err
}

// StockUnits sums the seller's units of the item over nodes.
func (r *SellerCoverRepo) StockUnits(ctx context.Context, sellerID, catalogItemID string) (int64, error) {
	var sum int64
	err := queryFor(ctx, r.pool).QueryRow(ctx, `
		SELECT COALESCE(SUM(available_qty), 0) FROM seller_stock_view WHERE seller_id = $1 AND catalog_item_id = $2`,
		sellerID, catalogItemID).Scan(&sum)
	return sum, err
}

// SellerDemand sums the owned lines released in [from, to) per (seller, item).
func (r *SellerCoverRepo) SellerDemand(ctx context.Context, from, to time.Time) ([]cover.SellerDemand, error) {
	rows, err := queryFor(ctx, r.pool).Query(ctx, `
		SELECT owner_ref, catalog_item_id, SUM(quantity)
		FROM demand_heat_lines
		WHERE owner_ref <> '' AND released_at >= $1 AND released_at < $2
		GROUP BY owner_ref, catalog_item_id
		ORDER BY owner_ref, catalog_item_id`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []cover.SellerDemand{}
	for rows.Next() {
		var d cover.SellerDemand
		if err := rows.Scan(&d.SellerID, &d.CatalogItemID, &d.Units); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (r *SellerCoverRepo) itemSums(ctx context.Context, query string, args ...any) (map[string]int64, error) {
	rows, err := queryFor(ctx, r.pool).Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var item string
		var sum int64
		if err := rows.Scan(&item, &sum); err != nil {
			return nil, err
		}
		out[item] = sum
	}
	return out, rows.Err()
}

// ReleasedUnits sums the lines released in [from, to) per item, every owner.
func (r *SellerCoverRepo) ReleasedUnits(ctx context.Context, from, to time.Time) (map[string]int64, error) {
	return r.itemSums(ctx, `
		SELECT catalog_item_id, SUM(quantity) FROM demand_heat_lines
		WHERE released_at >= $1 AND released_at < $2 GROUP BY catalog_item_id`, from, to)
}

// ForecastedUnits sums the stored forecast per item over the regions of the
// weeks whose Monday is in [from, to).
func (r *SellerCoverRepo) ForecastedUnits(ctx context.Context, method string, from, to time.Time) (map[string]int64, error) {
	return r.itemSums(ctx, `
		SELECT catalog_item_id, SUM(forecast_units) FROM demand_forecast_view
		WHERE method = $1 AND week_start >= ($2 AT TIME ZONE 'UTC')::date AND week_start < ($3 AT TIME ZONE 'UTC')::date
		GROUP BY catalog_item_id`, method, from, to)
}

const stateColumns = `seller_id, catalog_item_id, low, cover_back_days::float8, cover_fwd_days::float8, forward_basis, assessed_at`

// State returns the stored assessment.
func (r *SellerCoverRepo) State(ctx context.Context, sellerID, catalogItemID string) (cover.State, bool, error) {
	var s cover.State
	err := queryFor(ctx, r.pool).QueryRow(ctx,
		`SELECT `+stateColumns+` FROM seller_item_cover WHERE seller_id = $1 AND catalog_item_id = $2`, sellerID, catalogItemID).
		Scan(&s.SellerID, &s.CatalogItemID, &s.Low, &s.CoverBackDays, &s.CoverFwdDays, &s.ForwardBasis, &s.AssessedAt)
	if isNoRows(err) {
		return cover.State{}, false, nil
	}
	s.AssessedAt = s.AssessedAt.UTC()
	return s, err == nil, err
}

// SaveState inserts or overwrites the assessment.
func (r *SellerCoverRepo) SaveState(ctx context.Context, s cover.State) error {
	_, err := queryFor(ctx, r.pool).Exec(ctx, `
		INSERT INTO seller_item_cover (seller_id, catalog_item_id, low, cover_back_days, cover_fwd_days, forward_basis, assessed_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (seller_id, catalog_item_id) DO UPDATE
		SET low = EXCLUDED.low, cover_back_days = EXCLUDED.cover_back_days, cover_fwd_days = EXCLUDED.cover_fwd_days,
		    forward_basis = EXCLUDED.forward_basis, assessed_at = EXCLUDED.assessed_at`,
		s.SellerID, s.CatalogItemID, s.Low, s.CoverBackDays, s.CoverFwdDays, s.ForwardBasis, s.AssessedAt)
	return err
}

// Counts answers the assessed and low items of a seller.
func (r *SellerCoverRepo) Counts(ctx context.Context, sellerID string) (assessed, low int, err error) {
	err = queryFor(ctx, r.pool).QueryRow(ctx, `
		SELECT count(*), count(*) FILTER (WHERE low) FROM seller_item_cover WHERE seller_id = $1`, sellerID).Scan(&assessed, &low)
	return assessed, low, err
}

// LastAssessedAt is the newest assessment instant.
func (r *SellerCoverRepo) LastAssessedAt(ctx context.Context) (time.Time, bool, error) {
	var at *time.Time
	if err := queryFor(ctx, r.pool).QueryRow(ctx, `SELECT max(assessed_at) FROM seller_item_cover`).Scan(&at); err != nil {
		return time.Time{}, false, err
	}
	if at == nil {
		return time.Time{}, false, nil
	}
	return at.UTC(), true, nil
}
