//go:build integration

package postgres_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/claudioed/seller-inbound/internal/adapters/outbound/postgres"
	"github.com/claudioed/seller-inbound/internal/testing/pgtest"
)

// Record is idempotent and Missing answers the unrecorded ids in the order
// asked (ADR 0029).
func TestCatalogItemRepoRecordsAndReportsMissing(t *testing.T) {
	ctx := context.Background()
	repo := postgres.NewCatalogItemRepo(pgtest.NewPool(t))
	for range 2 {
		if err := repo.Record(ctx, "item-1"); err != nil {
			t.Fatal(err)
		}
	}
	got, err := repo.Missing(ctx, []string{"item-9", "item-1", "item-2"})
	if err != nil || !reflect.DeepEqual(got, []string{"item-9", "item-2"}) {
		t.Fatalf("missing = %v, %v", got, err)
	}
	if got, err = repo.Missing(ctx, []string{"item-1"}); err != nil || len(got) != 0 {
		t.Fatalf("missing = %v, %v", got, err)
	}
}
