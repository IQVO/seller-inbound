//go:build integration

package postgres_test

import (
	"testing"

	"github.com/claudioed/seller-inbound/internal/adapters/outbound/overduecontract"
	"github.com/claudioed/seller-inbound/internal/adapters/outbound/postgres"
	"github.com/claudioed/seller-inbound/internal/testing/pgtest"
)

func TestOverdueContractOnPostgres(t *testing.T) {
	overduecontract.Run(t, func(t *testing.T) overduecontract.Env {
		return overduecontract.Env{Shipments: postgres.NewShipmentRepo(pgtest.NewPool(t))}
	})
}
