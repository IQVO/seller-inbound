package inboundplan

import "github.com/claudioed/seller-inbound/internal/domain/shared"

// Entity is the CloudEvents entity segment of the InboundPlan's events.
const Entity = "inboundplan"

// InboundPlanConfirmed is raised by Confirm. Its fields are the model's data
// list. The placement fields are the facts of ADR 0015: placementOption
// always, the redistribution and the fee basis only for NETWORK_SPLIT.
type InboundPlanConfirmed struct {
	shared.Header
	PlanID            ID
	SellerID          string
	DestinationNodeID string
	Packing           PackingOption
	Lines             []Line
	PlacementOption   PlacementOption
	Redistribution    []RedistributionLine
	PlacementFeeBasis *FeeBasis
}

// EventName returns "InboundPlanConfirmed".
func (InboundPlanConfirmed) EventName() string { return "InboundPlanConfirmed" }

// Entity returns "inboundplan".
func (InboundPlanConfirmed) Entity() string { return Entity }

// SubjectID returns the planId.
func (e InboundPlanConfirmed) SubjectID() string { return string(e.PlanID) }

var _ shared.Event = InboundPlanConfirmed{}

// InboundPlacementConfirmed is raised when the seller confirms a placement
// option of a DRAFT plan (ADR 0023). It is an analytics fact: no PII, no money.
// CoverageBps is nil when the plan had no advice to measure against.
type InboundPlacementConfirmed struct {
	shared.Header
	PlanID       ID
	SellerID     string
	OptionID     string
	Kind         string
	EffortBand   string
	CoverageBps  *int
	OfferedKinds []string
	Basis        string
	Rehomed      bool
}

// EventName returns "InboundPlacementConfirmed".
func (InboundPlacementConfirmed) EventName() string { return "InboundPlacementConfirmed" }

// Entity returns "inboundplan".
func (InboundPlacementConfirmed) Entity() string { return Entity }

// SubjectID returns the planId.
func (e InboundPlacementConfirmed) SubjectID() string { return string(e.PlanID) }

var _ shared.Event = InboundPlacementConfirmed{}
