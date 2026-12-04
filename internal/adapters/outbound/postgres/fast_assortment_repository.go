package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/domain/fastassortment"
)

// FastAssortmentPlanRepo is the Postgres ports.FastAssortmentPlans.
type FastAssortmentPlanRepo struct{ pool *pgxpool.Pool }

// NewFastAssortmentPlanRepo constructs a FastAssortmentPlanRepo over pool.
func NewFastAssortmentPlanRepo(pool *pgxpool.Pool) *FastAssortmentPlanRepo {
	return &FastAssortmentPlanRepo{pool: pool}
}

var _ ports.FastAssortmentPlans = (*FastAssortmentPlanRepo)(nil)

type pickedJSON struct {
	Rank            int    `json:"rank"`
	CatalogItemID   string `json:"catalogItemId"`
	CoverUnits      int    `json:"coverUnits"`
	FootprintDm3    int    `json:"footprintDm3"`
	CompletedOrders int    `json:"completedOrders"`
	Score           int    `json:"score"`
}

func itemsToJSON(in []fastassortment.PickedItem) ([]byte, error) {
	out := make([]pickedJSON, len(in))
	for i, it := range in {
		out[i] = pickedJSON(it)
	}
	return json.Marshal(out)
}

func itemsFromJSON(raw []byte) ([]fastassortment.PickedItem, error) {
	var rows []pickedJSON
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	out := make([]fastassortment.PickedItem, len(rows))
	for i, it := range rows {
		out[i] = fastassortment.PickedItem(it)
	}
	return out, nil
}

const fastPlanColumns = `plan_id, node_id, region_id, method, basis, volume_dm3, cover_days, items, unknown_volume_items, spread_orders, state, created_at, superseded_at, version`

func scanFastPlan(row pgx.Row) (*fastassortment.Plan, error) {
	var (
		s          fastassortment.Snapshot
		state      string
		raw        []byte
		superseded *time.Time
	)
	if err := row.Scan(&s.ID, &s.NodeID, &s.RegionID, &s.Method, &s.Basis, &s.VolumeDm3, &s.CoverDays, &raw,
		&s.UnknownVolumeItems, &s.SpreadOrders, &state, &s.CreatedAt, &superseded, &s.Version); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ports.ErrNotFound
		}
		return nil, err
	}
	s.State, s.SupersededAt = fastassortment.State(state), zeroIfNil(superseded)
	var err error
	if s.Items, err = itemsFromJSON(raw); err != nil {
		return nil, err
	}
	return fastassortment.Restore(s)
}

// Get returns the plan or ports.ErrNotFound.
func (r *FastAssortmentPlanRepo) Get(ctx context.Context, id fastassortment.ID) (*fastassortment.Plan, error) {
	return scanFastPlan(queryFor(ctx, r.pool).QueryRow(ctx,
		`SELECT `+fastPlanColumns+` FROM fast_assortment_plans WHERE plan_id = $1`, string(id)))
}

// Save persists the plan under the concurrency rule of ports' package comment.
func (r *FastAssortmentPlanRepo) Save(ctx context.Context, p *fastassortment.Plan) error {
	s := p.Snapshot()
	raw, err := itemsToJSON(s.Items)
	if err != nil {
		return err
	}
	q := queryFor(ctx, r.pool)
	if s.Version == 1 {
		_, err := q.Exec(ctx, `
			INSERT INTO fast_assortment_plans (`+fastPlanColumns+`)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`,
			string(s.ID), s.NodeID, s.RegionID, s.Method, s.Basis, s.VolumeDm3, s.CoverDays, raw,
			s.UnknownVolumeItems, s.SpreadOrders, string(s.State), s.CreatedAt, nullTime(s.SupersededAt), s.Version)
		return saveErr(err)
	}
	tag, err := q.Exec(ctx, `
		UPDATE fast_assortment_plans SET state = $2, superseded_at = $3, version = $4
		WHERE plan_id = $1 AND version = $5`,
		string(s.ID), string(s.State), nullTime(s.SupersededAt), s.Version, s.Version-1)
	return updated(tag, err)
}

// LatestOf returns the node's newest plan, or ErrNotFound.
func (r *FastAssortmentPlanRepo) LatestOf(ctx context.Context, nodeID string) (*fastassortment.Plan, error) {
	return scanFastPlan(queryFor(ctx, r.pool).QueryRow(ctx, `
		SELECT `+fastPlanColumns+` FROM fast_assortment_plans WHERE node_id = $1
		ORDER BY created_at DESC, plan_id DESC LIMIT 1`, nodeID))
}

// List returns the plans newest first, keyset-paged after (afterCreatedAt, afterPlanID).
func (r *FastAssortmentPlanRepo) List(ctx context.Context, nodeID string, afterCreatedAt time.Time, afterPlanID string, limit int) ([]*fastassortment.Plan, error) {
	sql := `SELECT ` + fastPlanColumns + ` FROM fast_assortment_plans WHERE TRUE`
	var args []any
	if nodeID != "" {
		args = append(args, nodeID)
		sql += ` AND node_id = $` + strconv.Itoa(len(args))
	}
	if !afterCreatedAt.IsZero() {
		args = append(args, afterCreatedAt, afterPlanID)
		sql += ` AND (created_at, plan_id) < ($` + strconv.Itoa(len(args)-1) + `, $` + strconv.Itoa(len(args)) + `)`
	}
	args = append(args, limit)
	sql += ` ORDER BY created_at DESC, plan_id DESC LIMIT $` + strconv.Itoa(len(args))
	rows, err := queryFor(ctx, r.pool).Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*fastassortment.Plan{}
	for rows.Next() {
		p, err := scanFastPlan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// AssortmentFactsRepo is the Postgres ports.AssortmentFacts.
type AssortmentFactsRepo struct{ pool *pgxpool.Pool }

// NewAssortmentFactsRepo constructs an AssortmentFactsRepo over pool.
func NewAssortmentFactsRepo(pool *pgxpool.Pool) *AssortmentFactsRepo {
	return &AssortmentFactsRepo{pool: pool}
}

var _ ports.AssortmentFacts = (*AssortmentFactsRepo)(nil)

// RegionItemDemand sums the released units per item at the region's nodes.
func (r *AssortmentFactsRepo) RegionItemDemand(ctx context.Context, regionID string, from time.Time) ([]fastassortment.ItemUnits, error) {
	rows, err := queryFor(ctx, r.pool).Query(ctx, `
		SELECT d.catalog_item_id, SUM(d.quantity)
		FROM demand_heat_lines d
		JOIN node_inbound_views v ON v.node_id = d.node_id
		WHERE v.region_id = $1 AND d.released_at >= $2
		GROUP BY d.catalog_item_id
		HAVING SUM(d.quantity) > 0
		ORDER BY SUM(d.quantity) DESC, d.catalog_item_id`, regionID, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []fastassortment.ItemUnits{}
	for rows.Next() {
		var u fastassortment.ItemUnits
		if err := rows.Scan(&u.CatalogItemID, &u.Units); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// OrderLines answers every line of the orders that touch the region in [from, to].
func (r *AssortmentFactsRepo) OrderLines(ctx context.Context, regionID string, from, to time.Time) ([]fastassortment.OrderLine, error) {
	rows, err := queryFor(ctx, r.pool).Query(ctx, `
		SELECT d.order_id, d.catalog_item_id, d.node_id, COALESCE(v.region_id, ''), d.quantity
		FROM demand_heat_lines d
		LEFT JOIN node_inbound_views v ON v.node_id = d.node_id
		WHERE d.order_id <> '' AND d.released_at BETWEEN $2 AND $3
		  AND d.order_id IN (
		      SELECT d2.order_id FROM demand_heat_lines d2
		      JOIN node_inbound_views v2 ON v2.node_id = d2.node_id
		      WHERE v2.region_id = $1 AND d2.order_id <> '' AND d2.released_at BETWEEN $2 AND $3)
		ORDER BY d.order_id, d.assignment_id, d.group_no, d.line_no`, regionID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []fastassortment.OrderLine{}
	for rows.Next() {
		var l fastassortment.OrderLine
		if err := rows.Scan(&l.OrderID, &l.CatalogItemID, &l.NodeID, &l.RegionID, &l.Quantity); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// SaveItemVolume keeps the latest declaration of the item's unit volume.
func (r *AssortmentFactsRepo) SaveItemVolume(ctx context.Context, catalogItemID string, unitVolumeDm3 int, at time.Time) error {
	_, err := queryFor(ctx, r.pool).Exec(ctx, `
		INSERT INTO item_volume_view (catalog_item_id, unit_volume_dm3, as_of) VALUES ($1, $2, $3)
		ON CONFLICT (catalog_item_id) DO UPDATE SET unit_volume_dm3 = EXCLUDED.unit_volume_dm3, as_of = EXCLUDED.as_of
		WHERE item_volume_view.as_of <= EXCLUDED.as_of`, catalogItemID, unitVolumeDm3, at)
	return err
}

// ItemVolumes answers the known unit volumes of the items.
func (r *AssortmentFactsRepo) ItemVolumes(ctx context.Context, catalogItemIDs []string) (map[string]int, error) {
	out := map[string]int{}
	if len(catalogItemIDs) == 0 {
		return out, nil
	}
	rows, err := queryFor(ctx, r.pool).Query(ctx,
		`SELECT catalog_item_id, unit_volume_dm3 FROM item_volume_view WHERE catalog_item_id = ANY($1)`, catalogItemIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var dm3 int
		if err := rows.Scan(&id, &dm3); err != nil {
			return nil, err
		}
		out[id] = dm3
	}
	return out, rows.Err()
}
