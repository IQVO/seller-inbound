package kafka

import (
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/claudioed/seller-inbound/internal/adapters/kafka/cloudevents"
	"github.com/claudioed/seller-inbound/internal/application/outbox"
	"github.com/claudioed/seller-inbound/internal/domain/cover"
	"github.com/claudioed/seller-inbound/internal/domain/fastassortment"
	"github.com/claudioed/seller-inbound/internal/domain/forecast"
	"github.com/claudioed/seller-inbound/internal/domain/inboundplan"
	"github.com/claudioed/seller-inbound/internal/domain/inboundshipment"
	"github.com/claudioed/seller-inbound/internal/domain/placementplan"
	"github.com/claudioed/seller-inbound/internal/domain/seller"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// Topics this service publishes to (apis/asyncapi.yaml). The events other
// contexts consume leave through TopicEvents; the facts nobody consumes
// (the model marks them analytics only) leave through TopicAnalytics (ADR 0004).
const (
	TopicEvents    = "retailnetwork.seller-inbound.events"
	TopicAnalytics = "retailnetwork.seller-inbound.analytics"
)

// schemaVersion is the dataschema version of every payload below.
const schemaVersion = 1

// Wire payloads (CloudEvents `data`, camelCase JSON as in the AsyncAPI).
// Optional fields are omitted when unset; timestamps are RFC 3339 UTC;
// quantities are always eaches.

type sellerOnboardedData struct {
	SellerID    string `json:"sellerId"`
	Name        string `json:"name"`
	OnboardedAt string `json:"onboardedAt"`
}

type sellerSuspendedData struct {
	SellerID    string `json:"sellerId"`
	SuspendedAt string `json:"suspendedAt"`
	Reason      string `json:"reason,omitempty"`
}

type sellerReinstatedData struct {
	SellerID     string `json:"sellerId"`
	ReinstatedAt string `json:"reinstatedAt"`
}

type planLineData struct {
	CatalogItemID string `json:"catalogItemId"`
	GTIN          string `json:"gtin"`
	QtyEaches     int    `json:"qtyEaches"`
	// UnitVolumeDm3 is the seller-declared volume of one each, dm3; omitted
	// when undeclared (ADR 0015).
	UnitVolumeDm3 int `json:"unitVolumeDm3,omitempty"`
}

type redistributionData struct {
	NodeID    string `json:"nodeId"`
	LineNo    int    `json:"lineNo"`
	QtyEaches int    `json:"qtyEaches"`
}

type feeBasisData struct {
	Basis   string   `json:"basis"`
	Month   string   `json:"month"`
	Dm3     int64    `json:"dm3"`
	NodeIDs []string `json:"nodeIds"`
}

type planConfirmedData struct {
	PlanID            string `json:"planId"`
	SellerID          string `json:"sellerId"`
	DestinationNodeID string `json:"destinationNodeId"`
	PackingOption     string `json:"packingOption"`
	// PlacementOption is the ADR 0015 placement fact: SELLER_SPLIT or
	// NETWORK_SPLIT; the redistribution and the fee basis follow only for
	// NETWORK_SPLIT.
	PlacementOption   string               `json:"placementOption"`
	Lines             []planLineData       `json:"lines"`
	Redistribution    []redistributionData `json:"redistribution,omitempty"`
	PlacementFeeBasis *feeBasisData        `json:"placementFeeBasis,omitempty"`
	ConfirmedAt       string               `json:"confirmedAt"`
}

type contentData struct {
	CatalogItemID string `json:"catalogItemId"`
	GTIN          string `json:"gtin"`
	QtyEaches     int    `json:"qtyEaches"`
	Lot           string `json:"lot,omitempty"`
	Expiry        string `json:"expiry,omitempty"`
}

type dimsData struct {
	L int `json:"l"`
	W int `json:"w"`
	H int `json:"h"`
}

type cartonData struct {
	SSCC         string        `json:"sscc"`
	ParentSSCC   string        `json:"parentSscc,omitempty"`
	Kind         string        `json:"kind"`
	Contents     []contentData `json:"contents"`
	GrossWeightG int           `json:"grossWeightG"`
	DimsMm       dimsData      `json:"dimsMm"`
}

type labelledData struct {
	ShipmentID string       `json:"shipmentId"`
	PlanID     string       `json:"planId"`
	SellerID   string       `json:"sellerId"`
	NodeID     string       `json:"nodeId"`
	Cartons    []cartonData `json:"cartons"`
	LabelledAt string       `json:"labelledAt"`
}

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

type receivedCartonData struct {
	SSCC   string `json:"sscc"`
	Status string `json:"status"`
}

// receivedLineData is one line of InboundShipmentReceived.received (ADR 0014).
type receivedLineData struct {
	CatalogItemID string `json:"catalogItemId,omitempty"`
	GTIN          string `json:"gtin"`
	QtyEaches     int    `json:"qtyEaches"`
}

type receivedData struct {
	ShipmentID string               `json:"shipmentId"`
	SellerID   string               `json:"sellerId"`
	NodeID     string               `json:"nodeId"`
	Status     string               `json:"status"`
	Cartons    []receivedCartonData `json:"cartons"`
	ReceivedAt string               `json:"receivedAt"`
	// Received is always present, an empty array when nothing counts.
	Received []receivedLineData `json:"received"`
}

type discrepancyData struct {
	ShipmentID string `json:"shipmentId"`
	SellerID   string `json:"sellerId"`
	NodeID     string `json:"nodeId"`
	SSCC       string `json:"sscc,omitempty"`
	Kind       string `json:"kind"`
	Expected   string `json:"expected,omitempty"`
	Actual     string `json:"actual,omitempty"`
	RecordedAt string `json:"recordedAt"`
}

type violationData struct {
	SellerID   string `json:"sellerId"`
	ShipmentID string `json:"shipmentId,omitempty"`
	Code       string `json:"code"`
	RecordedAt string `json:"recordedAt"`
}

type placementSuggestionData struct {
	NodeID                string `json:"nodeId"`
	RegionID              string `json:"regionId"`
	SuggestedUnits        int    `json:"suggestedUnits"`
	RegionDemandUnits     int    `json:"regionDemandUnits"`
	NodeAvailabilityUnits int    `json:"nodeAvailabilityUnits"`
}

type placementPlanData struct {
	PlanID        string                    `json:"planId"`
	SellerID      string                    `json:"sellerId"`
	CatalogItemID string                    `json:"catalogItemId"`
	Basis         string                    `json:"basis"`
	Suggestions   []placementSuggestionData `json:"suggestions"`
	CreatedAt     string                    `json:"createdAt"`
}

// Encoder implements outbox.Encoder: each domain event becomes one
// outbox.Message holding the CloudEvents bytes, the Kafka key (the aggregate
// root id) and the content-type header. The CloudEvents `id` is minted HERE,
// once, and persisted with the outbox row, so a relay retry republishes the
// same id.
type Encoder struct {
	// NewID mints a CloudEvents id; uuid.NewString when nil.
	NewID func() string
}

// NewEncoder returns an Encoder minting random UUID v4 ids.
func NewEncoder() *Encoder { return &Encoder{NewID: uuid.NewString} }

var _ outbox.Encoder = (*Encoder)(nil)

// Encode encodes events in order.
func (e *Encoder) Encode(events ...shared.Event) ([]outbox.Message, error) {
	newID := e.NewID
	if newID == nil {
		newID = uuid.NewString
	}
	out := make([]outbox.Message, 0, len(events))
	for _, ev := range events {
		data, err := payloadFor(ev)
		if err != nil {
			return nil, err
		}
		stream, topic := streamFor(ev)
		msg, err := buildMessage(ev, newID(), topic, stream, data)
		if err != nil {
			return nil, err
		}
		out = append(out, msg)
	}
	return out, nil
}

// streamFor routes the events another context consumes to the events topic
// and every other fact to the analytics topic. PlacementPlanSuggested goes
// to the events topic with analytics as its only reader in v1 (ADR 0012), so
// an agreed consumer can subscribe later without a topic change.
// SellerSuspended and SellerReinstated are integration facts for
// offer-availability (ADR 0013) and leave ONLY through the events topic.
// InboundShipmentArrivalOverdue is an exception fact for the network (ADR 0025)
// and goes to the events topic too.
func streamFor(ev shared.Event) (stream, topic string) {
	switch ev.(type) {
	case inboundshipment.InboundShipmentLabelled, inboundshipment.InboundShipmentShipped, inboundshipment.InboundShipmentReceived,
		inboundshipment.InboundShipmentArrivalOverdue,
		placementplan.PlacementPlanSuggested, fastassortment.FastAssortmentSuggested, seller.SellerSuspended, seller.SellerReinstated:
		return cloudevents.StreamEvents, TopicEvents
	default:
		return cloudevents.StreamAnalytics, TopicAnalytics
	}
}

func buildMessage(ev shared.Event, id, topic, stream string, data any) (outbox.Message, error) {
	subject := ev.SubjectID()
	value, err := cloudevents.New(cloudevents.Spec{
		ID: id, Entity: ev.Entity(), EventName: ev.EventName(), Subject: subject,
		Time: ev.OccurredAt(), Stream: stream, Version: schemaVersion, Data: data,
	})
	if err != nil {
		return outbox.Message{}, fmt.Errorf("encode %s: %w", ev.EventName(), err)
	}
	ct := cloudevents.ContentTypeHeader()
	return outbox.Message{
		EventID:    id,
		Topic:      topic,
		EventType:  cloudevents.Type(ev.Entity(), ev.EventName()),
		Subject:    subject,
		Key:        []byte(subject),
		DataSchema: cloudevents.DataSchema(stream, ev.EventName(), schemaVersion),
		Value:      value,
		Headers:    []outbox.Header{{Key: ct.Key, Value: string(ct.Value)}},
	}, nil
}

func ts(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func payloadFor(ev shared.Event) (any, error) {
	switch e := ev.(type) {
	case seller.SellerOnboarded:
		return sellerOnboardedData{SellerID: string(e.SellerID), Name: e.Name, OnboardedAt: ts(e.At)}, nil
	case seller.SellerSuspended:
		return sellerSuspendedData{SellerID: string(e.SellerID), SuspendedAt: ts(e.At), Reason: e.Reason}, nil
	case seller.SellerReinstated:
		return sellerReinstatedData{SellerID: string(e.SellerID), ReinstatedAt: ts(e.At)}, nil
	case inboundplan.InboundPlanConfirmed:
		return planPayload(e), nil
	case placementplan.PlacementPlanSuggested:
		return placementPayload(e), nil
	case forecast.DemandForecastScored:
		return forecastPayload(e), nil
	case fastassortment.FastAssortmentSuggested:
		return fastAssortmentPayload(e), nil
	case cover.SellerItemCoverChanged:
		return coverPayload(e), nil
	case inboundplan.InboundPlacementConfirmed:
		return placementConfirmedPayload(e), nil
	default:
		return shipmentPayload(ev)
	}
}

func placementPayload(e placementplan.PlacementPlanSuggested) placementPlanData {
	suggestions := make([]placementSuggestionData, len(e.Suggestions))
	for i, s := range e.Suggestions {
		suggestions[i] = placementSuggestionData{NodeID: s.NodeID, RegionID: s.RegionID, SuggestedUnits: s.SuggestedUnits,
			RegionDemandUnits: s.Evidence.RegionDemandUnits, NodeAvailabilityUnits: s.Evidence.NodeAvailabilityUnits}
	}
	return placementPlanData{PlanID: string(e.PlanID), SellerID: e.SellerID, CatalogItemID: e.CatalogItemID,
		Basis: e.Basis, Suggestions: suggestions, CreatedAt: ts(e.CreatedAt)}
}

func planPayload(e inboundplan.InboundPlanConfirmed) planConfirmedData {
	lines := make([]planLineData, len(e.Lines))
	for i, l := range e.Lines {
		lines[i] = planLineData{CatalogItemID: l.CatalogItemID, GTIN: l.GTIN, QtyEaches: l.QtyEaches, UnitVolumeDm3: l.UnitVolumeDm3}
	}
	redistribution := make([]redistributionData, len(e.Redistribution))
	for i, r := range e.Redistribution {
		redistribution[i] = redistributionData{NodeID: r.NodeID, LineNo: r.LineNo, QtyEaches: r.QtyEaches}
	}
	var feeBasis *feeBasisData
	if e.PlacementFeeBasis != nil {
		feeBasis = &feeBasisData{Basis: e.PlacementFeeBasis.Basis, Month: e.PlacementFeeBasis.Month,
			Dm3: e.PlacementFeeBasis.Dm3, NodeIDs: e.PlacementFeeBasis.NodeIDs}
	}
	return planConfirmedData{PlanID: string(e.PlanID), SellerID: e.SellerID, DestinationNodeID: e.DestinationNodeID,
		PackingOption: string(e.Packing), PlacementOption: string(e.PlacementOption), Lines: lines,
		Redistribution: redistribution, PlacementFeeBasis: feeBasis, ConfirmedAt: ts(e.At)}
}

func receivedPayload(e inboundshipment.InboundShipmentReceived) receivedData {
	cartons := make([]receivedCartonData, len(e.Cartons))
	for i, c := range e.Cartons {
		cartons[i] = receivedCartonData{SSCC: c.SSCC, Status: string(c.Status)}
	}
	received := make([]receivedLineData, len(e.Received))
	for i, l := range e.Received {
		received[i] = receivedLineData{CatalogItemID: l.CatalogItemID, GTIN: l.GTIN, QtyEaches: l.QtyEaches}
	}
	return receivedData{ShipmentID: string(e.ShipmentID), SellerID: e.SellerID, NodeID: e.NodeID, Status: string(e.Status),
		Cartons: cartons, ReceivedAt: ts(e.ReceivedAt), Received: received}
}

func shipmentPayload(ev shared.Event) (any, error) {
	switch e := ev.(type) {
	case inboundshipment.InboundShipmentLabelled:
		return labelledPayload(e), nil
	case inboundshipment.InboundShipmentShipped:
		return shippedData{ShipmentID: string(e.ShipmentID), PlanID: e.PlanID, SellerID: e.SellerID, NodeID: e.NodeID, ShippedAt: ts(e.At)}, nil
	case inboundshipment.InboundShipmentReceived:
		return receivedPayload(e), nil
	case inboundshipment.InboundShipmentArrivalOverdue:
		return arrivalOverdueData{ShipmentID: string(e.ShipmentID), PlanID: e.PlanID, SellerID: e.SellerID, NodeID: e.NodeID,
			ShippedAt: ts(e.ShippedAt), ExpectedBy: ts(e.ExpectedBy), DetectedAt: ts(e.At)}, nil
	case inboundshipment.InboundDiscrepancyRecorded:
		return discrepancyData{ShipmentID: string(e.ShipmentID), SellerID: e.SellerID, NodeID: e.NodeID, SSCC: e.SSCC, Kind: e.Kind,
			Expected: e.Expected, Actual: e.Actual, RecordedAt: ts(e.At)}, nil
	case inboundshipment.SellerComplianceViolationRecorded:
		return violationData{SellerID: e.SellerID, ShipmentID: string(e.ShipmentID), Code: e.Code, RecordedAt: ts(e.At)}, nil
	default:
		return nil, fmt.Errorf("kafka encoder: %s is not a published event", ev.EventName())
	}
}

func labelledPayload(e inboundshipment.InboundShipmentLabelled) labelledData {
	cartons := make([]cartonData, len(e.Cartons))
	for i, c := range e.Cartons {
		contents := make([]contentData, len(c.Contents))
		for j, ct := range c.Contents {
			contents[j] = contentData{CatalogItemID: ct.CatalogItemID, GTIN: ct.GTIN, QtyEaches: ct.QtyEaches, Lot: ct.Lot, Expiry: ct.Expiry}
		}
		cartons[i] = cartonData{SSCC: c.SSCC, ParentSSCC: c.ParentSSCC, Kind: string(c.Kind), Contents: contents,
			GrossWeightG: c.GrossWeightG, DimsMm: dimsData{L: c.Dims.L, W: c.Dims.W, H: c.Dims.H}}
	}
	return labelledData{ShipmentID: string(e.ShipmentID), PlanID: e.PlanID, SellerID: e.SellerID, NodeID: e.NodeID,
		Cartons: cartons, LabelledAt: ts(e.At)}
}
