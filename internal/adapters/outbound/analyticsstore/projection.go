package analyticsstore

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/seller-inbound/internal/analytics/report"
)

// Projection is the Postgres WRITER (report.Projection). Apply claims the
// event id and projects the fact in ONE transaction: the id is recorded if and
// only if its effect is, so a failure anywhere leaves nothing behind and the
// redelivered event is applied afresh, while a replay of an applied id is a
// no-op.
type Projection struct {
	pool *pgxpool.Pool
}

// NewProjection constructs a Projection over the writer pool.
func NewProjection(pool *pgxpool.Pool) *Projection { return &Projection{pool: pool} }

var _ report.Projection = (*Projection)(nil)

const claimSQL = `
	INSERT INTO analytics_processed_events (event_id, event_type, occurred_at)
	VALUES ($1, $2, $3)
	ON CONFLICT (event_id) DO NOTHING`

const (
	insertPlanSQL = `
	INSERT INTO plan_confirmations (event_id, plan_id, seller_id, confirmed_at)
	VALUES ($1, $2, $3, $4)`

	insertAdvisorySQL = `
	INSERT INTO placement_advisories (event_id, plan_id, seller_id, catalog_item_id, created_at)
	VALUES ($1, $2, $3, $4, $5)`

	insertReceiptSQL = `
	INSERT INTO shipment_receipts (event_id, shipment_id, seller_id, received_at, node_id)
	VALUES ($1, $2, $3, $4, $5)`

	insertAdvisoryNodeSQL = `
	INSERT INTO placement_advisory_nodes (event_id, plan_id, node_id, region_id, suggested_units)
	VALUES ($1, $2, $3, $4, $5)`

	insertScoreSQL = `
	INSERT INTO forecast_scores (score_id, event_id, method, region_id, week_start, forecast_units, actual_units, abs_error_units, item_count, scored_at)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	ON CONFLICT (score_id) DO NOTHING`

	insertCoverSQL = `
	INSERT INTO seller_cover_events (event_id, seller_id, catalog_item_id, low, cover_back_days, cover_fwd_days, forward_basis, threshold_days, assessed_at)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`

	insertChoiceSQL = `
	INSERT INTO placement_choices (event_id, plan_id, seller_id, kind, effort_band, forecast_coverage_bps, rehomed, confirmed_at)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`

	insertLineSQL = `
	INSERT INTO received_stock_lines (event_id, gtin, catalog_item_id, qty_eaches, seller_id, received_at)
	VALUES ($1, $2, $3, $4, $5, $6)`
)

// Apply implements report.Projection.
func (p *Projection) Apply(ctx context.Context, e report.Event) (bool, error) {
	if err := e.Validate(); err != nil {
		return false, fmt.Errorf("%w: %w", report.ErrRejected, err)
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("analyticsstore: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // no-op once committed

	tag, err := tx.Exec(ctx, claimSQL, e.EventID, string(e.Kind), e.At)
	if err != nil {
		return false, classify(fmt.Errorf("analyticsstore: claim event %s: %w", e.EventID, err))
	}
	if tag.RowsAffected() == 0 {
		return false, nil // already applied: the deferred rollback ends the empty tx
	}
	if err := project(ctx, tx, e); err != nil {
		return false, classify(fmt.Errorf("analyticsstore: project %s %s: %w", e.Kind, e.EventID, err))
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("analyticsstore: commit: %w", err)
	}
	return true, nil
}

// errUnknownKind is deterministic: no retry can make the store accept it.
var errUnknownKind = errors.New("unknown event kind")

func project(ctx context.Context, tx pgx.Tx, e report.Event) error {
	switch e.Kind {
	case report.KindInboundPlanConfirmed:
		_, err := tx.Exec(ctx, insertPlanSQL, e.EventID, e.SubjectID, e.SellerID, e.OccurredAt)
		return err
	case report.KindPlacementPlanSuggested:
		return projectAdvisory(ctx, tx, e)
	case report.KindInboundShipmentReceived:
		return projectReceipt(ctx, tx, e)
	case report.KindDemandForecastScored:
		_, err := tx.Exec(ctx, insertScoreSQL, e.ScoreID(), e.EventID, e.Method, e.RegionID, e.WeekStart.UTC(),
			e.ForecastUnits, e.ActualUnits, e.AbsErrorUnits, e.ItemCount, e.OccurredAt)
		return err
	case report.KindSellerItemCoverChanged:
		_, err := tx.Exec(ctx, insertCoverSQL, e.EventID, e.SellerID, e.CatalogItemID, e.Low, e.CoverBackDays, e.CoverFwdDays,
			e.ForwardBasis, e.ThresholdDays, e.OccurredAt)
		return err
	case report.KindInboundPlacementConfirmed:
		_, err := tx.Exec(ctx, insertChoiceSQL, e.EventID, e.SubjectID, e.SellerID, e.OptionKind, e.EffortBand, e.CoverageBps, e.Rehomed, e.OccurredAt)
		return err
	default:
		return fmt.Errorf("%w %q", errUnknownKind, e.Kind)
	}
}

// projectAdvisory writes the advisory and one row per node it named.
func projectAdvisory(ctx context.Context, tx pgx.Tx, e report.Event) error {
	if _, err := tx.Exec(ctx, insertAdvisorySQL, e.EventID, e.SubjectID, e.SellerID, e.CatalogItemID, e.OccurredAt); err != nil {
		return err
	}
	for _, n := range e.Nodes {
		if _, err := tx.Exec(ctx, insertAdvisoryNodeSQL, e.EventID, e.SubjectID, n.NodeID, n.RegionID, n.SuggestedUnits); err != nil {
			return err
		}
	}
	return nil
}

// projectReceipt writes the receipt and one row per received item.
func projectReceipt(ctx context.Context, tx pgx.Tx, e report.Event) error {
	if _, err := tx.Exec(ctx, insertReceiptSQL, e.EventID, e.SubjectID, e.SellerID, e.OccurredAt, e.NodeID); err != nil {
		return err
	}
	for _, l := range e.Lines {
		if _, err := tx.Exec(ctx, insertLineSQL, e.EventID, l.GTIN, l.CatalogItemID, l.QtyEaches, e.SellerID, e.OccurredAt); err != nil {
			return err
		}
	}
	return nil
}

// classify wraps a Postgres data-exception (SQLSTATE class 22) or
// integrity-violation (class 23) error, and an unknown event kind, in
// report.ErrRejected: the same event can never succeed, so the consumer
// dead-letters it instead of retrying forever. Everything else (connection
// loss, timeouts, locks, failovers, a raised exception) stays transient.
func classify(err error) error {
	var pgErr *pgconn.PgError
	if errors.Is(err, errUnknownKind) || (errors.As(err, &pgErr) && deterministicClass(pgErr.Code)) {
		return fmt.Errorf("%w: %w", report.ErrRejected, err)
	}
	return err
}

// deterministicClass reports whether an SQLSTATE is in class 22 or 23.
func deterministicClass(code string) bool {
	return len(code) == 5 && (code[:2] == "22" || code[:2] == "23")
}
