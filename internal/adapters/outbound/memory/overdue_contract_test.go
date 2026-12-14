package memory_test

import (
	"testing"

	"github.com/claudioed/seller-inbound/internal/adapters/outbound/memory"
	"github.com/claudioed/seller-inbound/internal/adapters/outbound/overduecontract"
)

func TestOverdueContractOnTheMemoryTwin(t *testing.T) {
	overduecontract.Run(t, func(*testing.T) overduecontract.Env {
		return overduecontract.Env{Shipments: memory.NewStore().Shipments()}
	})
}
