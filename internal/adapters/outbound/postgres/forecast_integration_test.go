//go:build integration

package postgres_test

import (
	"testing"

	"github.com/claudioed/seller-inbound/internal/adapters/outbound/forecastcontract"
	"github.com/claudioed/seller-inbound/internal/adapters/outbound/postgres"
	"github.com/claudioed/seller-inbound/internal/testing/pgtest"
)

func TestForecastContractOnPostgres(t *testing.T) {
	forecastcontract.Run(t, func(t *testing.T) forecastcontract.Env {
		pool := pgtest.NewPool(t)
		return forecastcontract.Env{Calendar: postgres.NewDemandCalendarRepo(pool), Forecast: postgres.NewForecastRepo(pool),
			Nodes: postgres.NewNodeViewRepo(pool), Demand: postgres.NewDemandHeatRepo(pool)}
	})
}
