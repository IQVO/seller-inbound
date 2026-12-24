package kafka

import "github.com/claudioed/seller-inbound/internal/domain/cover"

// coverChangedData is the SellerItemCoverChanged payload (ADR 0021).
type coverChangedData struct {
	SellerID         string  `json:"sellerId"`
	CatalogItemID    string  `json:"catalogItemId"`
	Low              bool    `json:"low"`
	CoverBackDays    float64 `json:"coverBackDays"`
	CoverForwardDays float64 `json:"coverForwardDays"`
	ForwardBasis     string  `json:"forwardBasis"`
	ThresholdDays    int     `json:"thresholdDays"`
	AssessedAt       string  `json:"assessedAt"`
}

func coverPayload(e cover.SellerItemCoverChanged) coverChangedData {
	return coverChangedData{SellerID: e.SellerID, CatalogItemID: e.CatalogItemID, Low: e.Low, CoverBackDays: e.CoverBackDays,
		CoverForwardDays: e.CoverFwdDays, ForwardBasis: e.ForwardBasis, ThresholdDays: e.ThresholdDays, AssessedAt: ts(e.AssessedAt)}
}
