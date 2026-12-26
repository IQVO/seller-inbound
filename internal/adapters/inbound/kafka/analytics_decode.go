package kafka

import (
	"fmt"
	"time"

	ce "github.com/cloudevents/sdk-go/v2/event"

	"github.com/claudioed/seller-inbound/internal/adapters/kafka/cloudevents"
	"github.com/claudioed/seller-inbound/internal/analytics/report"
)

// The CloudEvents entity segments of this context's aggregates.
const (
	entityInboundPlan     = "inboundplan"
	entityInboundShipment = "inboundshipment"
	entityPlacementPlan   = "placementplan"
	entitySeller          = "seller"
	entityDemandForecast  = "demandforecast"
	entityFastAssortment  = "fastassortmentplan"
)

// projectedKinds maps the FULL CloudEvents type of each projected event
// (ADR 0017) to its report.Kind.
func projectedKinds() map[string]report.Kind {
	return map[string]report.Kind{
		cloudevents.Type(entityInboundPlan, string(report.KindInboundPlanConfirmed)):        report.KindInboundPlanConfirmed,
		cloudevents.Type(entityPlacementPlan, string(report.KindPlacementPlanSuggested)):    report.KindPlacementPlanSuggested,
		cloudevents.Type(entityInboundShipment, string(report.KindInboundShipmentReceived)): report.KindInboundShipmentReceived,
		cloudevents.Type(entityDemandForecast, string(report.KindDemandForecastScored)):     report.KindDemandForecastScored,
		cloudevents.Type(entitySeller, string(report.KindSellerItemCoverChanged)):           report.KindSellerItemCoverChanged,
		cloudevents.Type(entityInboundPlan, string(report.KindInboundPlacementConfirmed)):   report.KindInboundPlacementConfirmed,
	}
}

// acknowledgedTypes are this context's other published types: committed past
// without a warning, because no report needs them (ADR 0017).
func acknowledgedTypes() map[string]bool {
	return map[string]bool{
		cloudevents.Type(entityInboundShipment, "InboundShipmentLabelled"):       true,
		cloudevents.Type(entityInboundShipment, "InboundShipmentShipped"):        true,
		cloudevents.Type(entityInboundShipment, "InboundShipmentArrivalOverdue"): true,
		cloudevents.Type(entityInboundShipment, "InboundDiscrepancyRecorded"):    true,
		cloudevents.Type(entitySeller, "SellerOnboarded"):                        true,
		cloudevents.Type(entitySeller, "SellerSuspended"):                        true,
		cloudevents.Type(entitySeller, "SellerReinstated"):                       true,
		cloudevents.Type(entitySeller, "SellerComplianceViolationRecorded"):      true,
		cloudevents.Type(entityFastAssortment, "FastAssortmentSuggested"):        true,
	}
}

// receivedLineData is one item of InboundShipmentReceived.received.
type receivedLineData struct {
	CatalogItemID string `json:"catalogItemId"`
	GTIN          string `json:"gtin"`
	QtyEaches     int    `json:"qtyEaches"`
}

// suggestionData is one item of PlacementPlanSuggested.suggestions.
type suggestionData struct {
	NodeID         string `json:"nodeId"`
	RegionID       string `json:"regionId"`
	SuggestedUnits int    `json:"suggestedUnits"`
}

// analyticsData is the union of the payload fields the projection reads,
// hand-mirrored from apis/asyncapi.yaml (never imported from the encoder).
// Unknown fields are ignored; an absent timestamp stays zero.
type analyticsData struct {
	PlanID        string             `json:"planId"`
	ShipmentID    string             `json:"shipmentId"`
	SellerID      string             `json:"sellerId"`
	CatalogItemID string             `json:"catalogItemId"`
	ConfirmedAt   time.Time          `json:"confirmedAt"`
	CreatedAt     time.Time          `json:"createdAt"`
	ReceivedAt    time.Time          `json:"receivedAt"`
	Received      []receivedLineData `json:"received"`
	NodeID        string             `json:"nodeId"`
	Suggestions   []suggestionData   `json:"suggestions"`

	// DemandForecastScored (ADR 0019).
	Method        string    `json:"method"`
	RegionID      string    `json:"regionId"`
	WeekStart     string    `json:"weekStart"`
	ForecastUnits int       `json:"forecastUnits"`
	ActualUnits   int       `json:"actualUnits"`
	AbsErrorUnits int       `json:"absErrorUnits"`
	ItemCount     int       `json:"itemCount"`
	ScoredAt      time.Time `json:"scoredAt"`

	// SellerItemCoverChanged (ADR 0021).
	Low              bool      `json:"low"`
	CoverBackDays    float64   `json:"coverBackDays"`
	CoverForwardDays float64   `json:"coverForwardDays"`
	ForwardBasis     string    `json:"forwardBasis"`
	ThresholdDays    int       `json:"thresholdDays"`
	AssessedAt       time.Time `json:"assessedAt"`

	// InboundPlacementConfirmed (ADR 0023); its instant is confirmedAt.
	Kind                string `json:"kind"`
	EffortBand          string `json:"effortBand"`
	ForecastCoverageBps *int   `json:"forecastCoverageBps"`
	Rehomed             bool   `json:"rehomed"`
}

// toEvent decodes and validates a CloudEvent of a projected kind. Every error
// is deterministic: the same bytes can never pass.
func toEvent(kind report.Kind, evt ce.Event) (report.Event, error) {
	var d analyticsData
	if err := evt.DataAs(&d); err != nil {
		return report.Event{}, fmt.Errorf("decode %s %s data: %w", kind, evt.ID(), describeDecode(evt, new(analyticsData)))
	}
	if kind == report.KindDemandForecastScored {
		return toScoredEvent(d, evt)
	}
	if kind == report.KindSellerItemCoverChanged {
		return toCoverEvent(d, evt)
	}
	if kind == report.KindInboundPlacementConfirmed {
		return toChoiceEvent(d, evt)
	}
	subjectOf, occurredAt := d.aggregate(kind)
	if subjectOf == "" || subjectOf != evt.Subject() {
		return report.Event{}, fmt.Errorf("%s %s: the aggregate id %q does not match the subject %q", kind, evt.ID(), subjectOf, evt.Subject())
	}
	e := report.Event{
		Kind: kind, EventID: evt.ID(), At: evt.Time().UTC(), SubjectID: subjectOf, SellerID: d.SellerID,
		OccurredAt: occurredAt.UTC(), CatalogItemID: d.CatalogItemID, NodeID: d.NodeID,
	}
	for _, n := range d.Suggestions {
		e.Nodes = append(e.Nodes, report.AdvisoryNode{NodeID: n.NodeID, RegionID: n.RegionID, SuggestedUnits: n.SuggestedUnits})
	}
	for _, l := range d.Received {
		e.Lines = append(e.Lines, report.ReceivedLine{GTIN: l.GTIN, CatalogItemID: l.CatalogItemID, QtyEaches: l.QtyEaches})
	}
	if err := e.Validate(); err != nil {
		return report.Event{}, err
	}
	return e, nil
}

// aggregate is the aggregate id a kind's event is about and its business
// instant: the plan and `confirmedAt`, the advisory's plan and `createdAt`, or
// the shipment and `receivedAt`.
func (d analyticsData) aggregate(kind report.Kind) (id string, at time.Time) {
	switch kind {
	case report.KindInboundPlanConfirmed:
		return d.PlanID, d.ConfirmedAt
	case report.KindPlacementPlanSuggested:
		return d.PlanID, d.CreatedAt
	default:
		return d.ShipmentID, d.ReceivedAt
	}
}

// toScoredEvent decodes a DemandForecastScored: it has no seller, its week is
// a plain date, and its subject must be the score id the payload derives.
func toScoredEvent(d analyticsData, evt ce.Event) (report.Event, error) {
	week, err := time.Parse("2006-01-02", d.WeekStart)
	if err != nil {
		return report.Event{}, fmt.Errorf("%s %s: weekStart %q is not a date (YYYY-MM-DD)", report.KindDemandForecastScored, evt.ID(), d.WeekStart)
	}
	e := report.Event{Kind: report.KindDemandForecastScored, EventID: evt.ID(), At: evt.Time().UTC(), OccurredAt: d.ScoredAt.UTC(),
		Method: d.Method, RegionID: d.RegionID, WeekStart: week, ForecastUnits: d.ForecastUnits, ActualUnits: d.ActualUnits,
		AbsErrorUnits: d.AbsErrorUnits, ItemCount: d.ItemCount}
	e.SubjectID = e.ScoreID()
	if e.SubjectID != evt.Subject() {
		return report.Event{}, fmt.Errorf("%s %s: the score id %q does not match the subject %q", report.KindDemandForecastScored, evt.ID(), e.SubjectID, evt.Subject())
	}
	if err := e.Validate(); err != nil {
		return report.Event{}, err
	}
	return e, nil
}

// toCoverEvent decodes a SellerItemCoverChanged: its subject is the sellerId and
// its business instant the assessment.
func toCoverEvent(d analyticsData, evt ce.Event) (report.Event, error) {
	if d.SellerID == "" || d.SellerID != evt.Subject() {
		return report.Event{}, fmt.Errorf("%s %s: the sellerId %q does not match the subject %q", report.KindSellerItemCoverChanged, evt.ID(), d.SellerID, evt.Subject())
	}
	e := report.Event{Kind: report.KindSellerItemCoverChanged, EventID: evt.ID(), At: evt.Time().UTC(), SubjectID: d.SellerID, SellerID: d.SellerID,
		OccurredAt: d.AssessedAt.UTC(), CatalogItemID: d.CatalogItemID, Low: d.Low, CoverBackDays: d.CoverBackDays, CoverFwdDays: d.CoverForwardDays,
		ForwardBasis: d.ForwardBasis, ThresholdDays: d.ThresholdDays}
	if err := e.Validate(); err != nil {
		return report.Event{}, err
	}
	return e, nil
}

// toChoiceEvent decodes an InboundPlacementConfirmed: its subject is the planId
// and its business instant confirmedAt.
func toChoiceEvent(d analyticsData, evt ce.Event) (report.Event, error) {
	if d.PlanID == "" || d.PlanID != evt.Subject() {
		return report.Event{}, fmt.Errorf("%s %s: the aggregate id %q does not match the subject %q", report.KindInboundPlacementConfirmed, evt.ID(), d.PlanID, evt.Subject())
	}
	e := report.Event{Kind: report.KindInboundPlacementConfirmed, EventID: evt.ID(), At: evt.Time().UTC(), SubjectID: d.PlanID, SellerID: d.SellerID,
		OccurredAt: d.ConfirmedAt.UTC(), OptionKind: d.Kind, EffortBand: d.EffortBand, CoverageBps: d.ForecastCoverageBps, Rehomed: d.Rehomed}
	if err := e.Validate(); err != nil {
		return report.Event{}, err
	}
	return e, nil
}
