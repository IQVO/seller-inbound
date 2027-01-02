package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/seller-inbound/internal/application/ports"
)

// CatalogItemRepo is the Postgres ports.CatalogItems.
type CatalogItemRepo struct{ pool *pgxpool.Pool }

// NewCatalogItemRepo constructs a CatalogItemRepo over pool.
func NewCatalogItemRepo(pool *pgxpool.Pool) *CatalogItemRepo { return &CatalogItemRepo{pool: pool} }

var _ ports.CatalogItems = (*CatalogItemRepo)(nil)

// Record remembers the item.
func (r *CatalogItemRepo) Record(ctx context.Context, id string) error {
	_, err := queryFor(ctx, r.pool).Exec(ctx,
		`INSERT INTO catalog_item_view (catalog_item_id) VALUES ($1) ON CONFLICT (catalog_item_id) DO NOTHING`, id)
	return err
}

// Missing answers which of the ids are not recorded, in the order given.
func (r *CatalogItemRepo) Missing(ctx context.Context, ids []string) ([]string, error) {
	rows, err := queryFor(ctx, r.pool).Query(ctx, `
		SELECT wanted.id FROM unnest($1::text[]) WITH ORDINALITY AS wanted(id, n)
		WHERE NOT EXISTS (SELECT 1 FROM catalog_item_view v WHERE v.catalog_item_id = wanted.id)
		ORDER BY wanted.n`, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
