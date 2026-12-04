//go:build integration

package postgres_test

import (
	"testing"

	"github.com/claudioed/seller-inbound/internal/adapters/outbound/covercontract"
	"github.com/claudioed/seller-inbound/internal/adapters/outbound/postgres"
	"github.com/claudioed/seller-inbound/internal/testing/pgtest"
)

func TestCoverContractOnPostgres(t *testing.T) {
	covercontract.Run(t, func(t *testing.T) covercontract.Env {
		pool := pgtest.NewPool(t)
		return covercontract.Env{Cover: postgres.NewSellerCoverRepo(pool), Demand: postgres.NewDemandHeatRepo(pool), Forecasts: postgres.NewForecastRepo(pool)}
	})
}
