package memory_test

import (
	"testing"

	"github.com/claudioed/seller-inbound/internal/adapters/outbound/fastassortmentcontract"
	"github.com/claudioed/seller-inbound/internal/adapters/outbound/memory"
)

func TestFastAssortmentContractOnTheMemoryTwin(t *testing.T) {
	fastassortmentcontract.Run(t, func(*testing.T) fastassortmentcontract.Env {
		s := memory.NewStore()
		return fastassortmentcontract.Env{Plans: s.FastAssortmentPlans(), Facts: s.AssortmentFacts(), Nodes: s.Nodes(), Demand: s.DemandHeat()}
	})
}
