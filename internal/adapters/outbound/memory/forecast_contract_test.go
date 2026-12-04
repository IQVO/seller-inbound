package memory_test

import (
	"testing"

	"github.com/claudioed/seller-inbound/internal/adapters/outbound/forecastcontract"
	"github.com/claudioed/seller-inbound/internal/adapters/outbound/memory"
)

func TestForecastContractOnTheMemoryTwin(t *testing.T) {
	forecastcontract.Run(t, func(*testing.T) forecastcontract.Env {
		s := memory.NewStore()
		return forecastcontract.Env{Calendar: s.Calendar(), Forecast: s.Forecasts(), Nodes: s.Nodes(), Demand: s.DemandHeat()}
	})
}
