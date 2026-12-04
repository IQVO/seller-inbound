package kafka

import "github.com/claudioed/seller-inbound/internal/domain/fastassortment"

// fastItemData is one advised item of FastAssortmentSuggested (ADR 0020).
type fastItemData struct {
	Rank            int    `json:"rank"`
	CatalogItemID   string `json:"catalogItemId"`
	CoverUnits      int    `json:"coverUnits"`
	FootprintDm3    int    `json:"footprintDm3"`
	CompletedOrders int    `json:"completedOrders"`
	Score           int    `json:"score"`
}

// fastAssortmentData is the FastAssortmentSuggested payload (ADR 0020).
type fastAssortmentData struct {
	PlanID             string         `json:"planId"`
	NodeID             string         `json:"nodeId"`
	RegionID           string         `json:"regionId"`
	Method             string         `json:"method"`
	Basis              string         `json:"basis"`
	VolumeDm3          int            `json:"volumeDm3"`
	CoverDays          int            `json:"coverDays"`
	Items              []fastItemData `json:"items"`
	UnknownVolumeItems int            `json:"unknownVolumeItems"`
	SpreadOrders       int            `json:"spreadOrders"`
	CreatedAt          string         `json:"createdAt"`
}

func fastAssortmentPayload(e fastassortment.FastAssortmentSuggested) fastAssortmentData {
	items := make([]fastItemData, len(e.Items))
	for i, it := range e.Items {
		items[i] = fastItemData(it)
	}
	return fastAssortmentData{PlanID: string(e.PlanID), NodeID: e.NodeID, RegionID: e.RegionID, Method: e.Method, Basis: e.Basis,
		VolumeDm3: e.VolumeDm3, CoverDays: e.CoverDays, Items: items, UnknownVolumeItems: e.UnknownVolumeItems,
		SpreadOrders: e.SpreadOrders, CreatedAt: ts(e.CreatedAt)}
}
