package memory_test

import (
	"testing"

	"github.com/claudioed/seller-inbound/internal/adapters/outbound/listingcontract"
	"github.com/claudioed/seller-inbound/internal/adapters/outbound/memory"
	"github.com/claudioed/seller-inbound/internal/application/ports"
)

func TestListingContractOnTheMemoryTwin(t *testing.T) {
	listingcontract.Run(t, func(*testing.T) ports.ListingView { return memory.NewStore().Listings() })
}
