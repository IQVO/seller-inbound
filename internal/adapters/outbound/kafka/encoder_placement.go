package kafka

import "github.com/claudioed/seller-inbound/internal/domain/inboundplan"

// placementConfirmedData is the InboundPlacementConfirmed payload (ADR 0023).
type placementConfirmedData struct {
	PlanID              string   `json:"planId"`
	SellerID            string   `json:"sellerId"`
	OptionID            string   `json:"optionId"`
	Kind                string   `json:"kind"`
	EffortBand          string   `json:"effortBand"`
	ForecastCoverageBps *int     `json:"forecastCoverageBps,omitempty"`
	OfferedKinds        []string `json:"offeredKinds"`
	Basis               string   `json:"basis"`
	Rehomed             bool     `json:"rehomed"`
	ConfirmedAt         string   `json:"confirmedAt"`
}

func placementConfirmedPayload(e inboundplan.InboundPlacementConfirmed) placementConfirmedData {
	kinds := e.OfferedKinds
	if kinds == nil {
		kinds = []string{}
	}
	return placementConfirmedData{PlanID: string(e.PlanID), SellerID: e.SellerID, OptionID: e.OptionID, Kind: e.Kind, EffortBand: e.EffortBand,
		ForecastCoverageBps: e.CoverageBps, OfferedKinds: kinds, Basis: e.Basis, Rehomed: e.Rehomed, ConfirmedAt: ts(e.At)}
}
