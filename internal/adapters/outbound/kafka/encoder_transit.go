package kafka

import "github.com/claudioed/seller-inbound/internal/domain/inboundshipment"

// shippedData is InboundShipmentShipped.data.
type shippedData struct {
	ShipmentID string `json:"shipmentId"`
	PlanID     string `json:"planId"`
	SellerID   string `json:"sellerId"`
	NodeID     string `json:"nodeId"`
	ShippedAt  string `json:"shippedAt"`
}

// arrivalOverdueData is InboundShipmentArrivalOverdue.data (ADR 0025; phase,
// lastReceiptAt and outstanding added by ADR 0026, additively).
type arrivalOverdueData struct {
	ShipmentID    string          `json:"shipmentId"`
	PlanID        string          `json:"planId"`
	SellerID      string          `json:"sellerId"`
	NodeID        string          `json:"nodeId"`
	ShippedAt     string          `json:"shippedAt"`
	ExpectedBy    string          `json:"expectedBy"`
	DetectedAt    string          `json:"detectedAt"`
	Phase         string          `json:"phase"`
	LastReceiptAt string          `json:"lastReceiptAt,omitempty"`
	Outstanding   outstandingData `json:"outstanding"`
}

type outstandingData struct {
	OpenCartons int                   `json:"openCartons"`
	Lines       []outstandingLineData `json:"lines"`
}

type outstandingLineData struct {
	CatalogItemID     string `json:"catalogItemId"`
	GTIN              string `json:"gtin"`
	ExpectedQtyEaches int    `json:"expectedQtyEaches"`
	ReceivedQtyEaches int    `json:"receivedQtyEaches"`
}

func shippedPayload(e inboundshipment.InboundShipmentShipped) shippedData {
	return shippedData{ShipmentID: string(e.ShipmentID), PlanID: e.PlanID, SellerID: e.SellerID, NodeID: e.NodeID, ShippedAt: ts(e.At)}
}

func arrivalOverduePayload(e inboundshipment.InboundShipmentArrivalOverdue) arrivalOverdueData {
	lines := make([]outstandingLineData, 0, len(e.Outstanding.Lines))
	for _, l := range e.Outstanding.Lines {
		lines = append(lines, outstandingLineData{CatalogItemID: l.CatalogItemID, GTIN: l.GTIN,
			ExpectedQtyEaches: l.ExpectedQtyEaches, ReceivedQtyEaches: l.ReceivedQtyEaches})
	}
	out := arrivalOverdueData{ShipmentID: string(e.ShipmentID), PlanID: e.PlanID, SellerID: e.SellerID, NodeID: e.NodeID,
		ShippedAt: ts(e.ShippedAt), ExpectedBy: ts(e.ExpectedBy), DetectedAt: ts(e.At), Phase: string(e.Phase),
		Outstanding: outstandingData{OpenCartons: e.Outstanding.OpenCartons, Lines: lines}}
	if !e.LastReceiptAt.IsZero() {
		out.LastReceiptAt = ts(e.LastReceiptAt)
	}
	return out
}
