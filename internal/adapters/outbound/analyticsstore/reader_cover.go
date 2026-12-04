package analyticsstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/claudioed/seller-inbound/internal/analytics/report"
)

// coverDaysSQL: per UTC day that has a cover event in the range, the latest
// event of every (seller, item) before the end of that day (a pair last changed
// before the range still counts), and how many of them are low.
//
//	$1 from, $2 to
const coverDaysSQL = `
	WITH days AS (
		SELECT DISTINCT (assessed_at AT TIME ZONE 'UTC')::date AS day
		FROM seller_cover_events WHERE assessed_at >= $1 AND assessed_at < $2
	)
	SELECT d.day, count(*), count(*) FILTER (WHERE l.low)
	FROM days d
	CROSS JOIN LATERAL (
		SELECT DISTINCT ON (e.seller_id, e.catalog_item_id) e.low
		FROM seller_cover_events e
		WHERE e.assessed_at < ((d.day + 1)::timestamp AT TIME ZONE 'UTC')
		ORDER BY e.seller_id, e.catalog_item_id, e.assessed_at DESC, e.event_id DESC
	) l
	GROUP BY d.day
	ORDER BY d.day`

// CoverDays implements report.Reader.
func (r *Reader) CoverDays(ctx context.Context, rg report.Range) ([]report.DayCover, error) {
	return collect(ctx, r.pool, coverDaysSQL, func(rows pgx.Rows) (report.DayCover, error) {
		var d report.DayCover
		err := rows.Scan(&d.Day, &d.Assessed, &d.Low)
		d.Day = d.Day.UTC()
		return d, err
	}, rg.From, rg.To)
}
