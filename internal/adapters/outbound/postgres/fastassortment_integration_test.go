//go:build integration

package postgres_test

import (
	"testing"

	"github.com/claudioed/seller-inbound/internal/adapters/outbound/fastassortmentcontract"
	"github.com/claudioed/seller-inbound/internal/adapters/outbound/postgres"
	"github.com/claudioed/seller-inbound/internal/testing/pgtest"
)

func TestFastAssortmentContractOnPostgres(t *testing.T) {
	fastassortmentcontract.Run(t, func(t *testing.T) fastassortmentcontract.Env {
		pool := pgtest.NewPool(t)
		return fastassortmentcontract.Env{Plans: postgres.NewFastAssortmentPlanRepo(pool), Facts: postgres.NewAssortmentFactsRepo(pool),
			Nodes: postgres.NewNodeViewRepo(pool), Demand: postgres.NewDemandHeatRepo(pool)}
	})
}
