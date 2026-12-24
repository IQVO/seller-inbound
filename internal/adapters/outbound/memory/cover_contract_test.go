package memory_test

import (
	"testing"

	"github.com/claudioed/seller-inbound/internal/adapters/outbound/covercontract"
	"github.com/claudioed/seller-inbound/internal/adapters/outbound/memory"
)

func TestCoverContractOnTheMemoryTwin(t *testing.T) {
	covercontract.Run(t, func(*testing.T) covercontract.Env {
		s := memory.NewStore()
		return covercontract.Env{Cover: s.Cover(), Demand: s.DemandHeat(), Forecasts: s.Forecasts()}
	})
}
