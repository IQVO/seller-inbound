package analyticsstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/claudioed/seller-inbound/internal/analytics/report"
)

// choiceDaysSQL: per UTC day that has a placement choice in the range, how many
// choices, how many of the optimized split, and the sum and count of the
// coverage of those that carry one.
//
//	$1 from, $2 to
const choiceDaysSQL = `
	SELECT (confirmed_at AT TIME ZONE 'UTC')::date AS day,
		count(*),
		count(*) FILTER (WHERE kind = 'OPTIMIZED_SPLIT'),
		coalesce(sum(forecast_coverage_bps), 0)::bigint,
		count(forecast_coverage_bps)
	FROM placement_choices
	WHERE confirmed_at >= $1 AND confirmed_at < $2
	GROUP BY day
	ORDER BY day`

// ChoiceDays implements report.Reader.
func (r *Reader) ChoiceDays(ctx context.Context, rg report.Range) ([]report.DayChoices, error) {
	return collect(ctx, r.pool, choiceDaysSQL, func(rows pgx.Rows) (report.DayChoices, error) {
		var d report.DayChoices
		err := rows.Scan(&d.Day, &d.Choices, &d.Optimized, &d.CoverageSum, &d.CoverageCount)
		d.Day = d.Day.UTC()
		return d, err
	}, rg.From, rg.To)
}
