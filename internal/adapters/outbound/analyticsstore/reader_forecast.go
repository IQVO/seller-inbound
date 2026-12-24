package analyticsstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/claudioed/seller-inbound/internal/analytics/report"
)

// scoresSQL: the scores of the method for the weeks whose Monday is in the
// range.
//
//	$1 from, $2 to, $3 method
const scoresSQL = `
	SELECT week_start, region_id, forecast_units, actual_units, abs_error_units, item_count
	FROM forecast_scores
	WHERE method = $3 AND week_start >= ($1 AT TIME ZONE 'UTC')::date AND week_start < ($2 AT TIME ZONE 'UTC')::date
	ORDER BY week_start, region_id`

// ForecastScores implements report.Reader.
func (r *Reader) ForecastScores(ctx context.Context, rg report.Range) ([]report.WeekRegionScore, error) {
	return collect(ctx, r.pool, scoresSQL, func(rows pgx.Rows) (report.WeekRegionScore, error) {
		var s report.WeekRegionScore
		err := rows.Scan(&s.WeekStart, &s.RegionID, &s.ForecastUnits, &s.ActualUnits, &s.AbsErrorUnits, &s.ItemCount)
		s.WeekStart = s.WeekStart.UTC()
		return s, err
	}, rg.From, rg.To, report.ForecastMethod())
}

// placementSQL: the advisories created in the range that named a node, per UTC
// week of creation, and how many of them were followed, in [created, created
// + 28 days), by a receipt of the same seller with a line of the same item at
// a node they named.
//
//	$1 from, $2 to, $3 hit window in days
const placementSQL = `
	WITH adv AS (
		SELECT a.event_id, a.seller_id, a.catalog_item_id, a.created_at,
		       date_trunc('week', a.created_at AT TIME ZONE 'UTC')::date AS week_start
		FROM placement_advisories a
		WHERE a.created_at >= $1 AND a.created_at < $2
		  AND EXISTS (SELECT 1 FROM placement_advisory_nodes n WHERE n.event_id = a.event_id)
	)
	SELECT week_start, count(*),
	       count(*) FILTER (WHERE EXISTS (
	           SELECT 1
	           FROM placement_advisory_nodes n
	           JOIN shipment_receipts r ON r.node_id = n.node_id AND r.seller_id = adv.seller_id
	           JOIN received_stock_lines l ON l.event_id = r.event_id AND l.catalog_item_id = adv.catalog_item_id
	           WHERE n.event_id = adv.event_id
	             AND r.received_at >= adv.created_at
	             AND r.received_at < adv.created_at + make_interval(days => $3::int)))
	FROM adv
	GROUP BY week_start
	ORDER BY week_start`

// PlacementWeeks implements report.Reader.
func (r *Reader) PlacementWeeks(ctx context.Context, rg report.Range) ([]report.WeekPlacement, error) {
	return collect(ctx, r.pool, placementSQL, func(rows pgx.Rows) (report.WeekPlacement, error) {
		var p report.WeekPlacement
		err := rows.Scan(&p.WeekStart, &p.Advisories, &p.Hits)
		p.WeekStart = p.WeekStart.UTC()
		return p, err
	}, rg.From, rg.To, report.PlacementHitDays())
}
