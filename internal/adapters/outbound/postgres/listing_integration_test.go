//go:build integration

package postgres_test

import (
	"testing"

	"github.com/claudioed/seller-inbound/internal/adapters/outbound/listingcontract"
	"github.com/claudioed/seller-inbound/internal/adapters/outbound/postgres"
	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/testing/pgtest"
)

func TestListingContractOnPostgres(t *testing.T) {
	listingcontract.Run(t, func(t *testing.T) ports.ListingView { return postgres.NewListingRepo(pgtest.NewPool(t)) })
}
