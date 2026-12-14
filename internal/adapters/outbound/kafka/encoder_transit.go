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

// arrivalOverdueData is InboundShipmentArrivalOverdue.data (ADR 0025).
type arrivalOverdueData struct {
	ShipmentID string `json:"shipmentId"`
	PlanID     string `json:"planId"`
	SellerID   string `json:"sellerId"`
	NodeID     string `json:"nodeId"`
	ShippedAt  string `json:"shippedAt"`
	ExpectedBy string `json:"expectedBy"`
	DetectedAt string `json:"detectedAt"`
}

func shippedPayload(e inboundshipment.InboundShipmentShipped) shippedData {
	return shippedData{ShipmentID: string(e.ShipmentID), PlanID: e.PlanID, SellerID: e.SellerID, NodeID: e.NodeID, ShippedAt: ts(e.At)}
}

func arrivalOverduePayload(e inboundshipment.InboundShipmentArrivalOverdue) arrivalOverdueData {
	return arrivalOverdueData{ShipmentID: string(e.ShipmentID), PlanID: e.PlanID, SellerID: e.SellerID, NodeID: e.NodeID,
		ShippedAt: ts(e.ShippedAt), ExpectedBy: ts(e.ExpectedBy), DetectedAt: ts(e.At)}
}
