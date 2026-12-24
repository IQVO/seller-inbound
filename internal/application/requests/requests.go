// Package requests holds the inputs of the use cases: what a REST body or a
// consumed event carries once the adapter has decoded it. They are plain data;
// the domain validates the values.
package requests

import "time"

// OnboardSeller is command OnboardSeller.
type OnboardSeller struct {
	SellerID string
	Name     string
}

// SuspendSeller is command SuspendSeller; Reason is optional.
type SuspendSeller struct {
	SellerID string
	Reason   string
}

// PlanLine is one line of an inbound plan, in eaches. GTIN is as sent.
// UnitVolumeDm3 is the seller-declared volume of one each (0 = undeclared,
// ADR 0015).
type PlanLine struct {
	CatalogItemID string
	GTIN          string
	QtyEaches     int
	UnitVolumeDm3 int
}

// CreateInboundPlan is command CreateInboundPlan. PlacementOption is ""
// (SELLER_SPLIT) or NETWORK_SPLIT (ADR 0015).
type CreateInboundPlan struct {
	SellerID          string
	DestinationNodeID string
	PackingOption     string
	PlacementOption   string
	Lines             []PlanLine
}

// Content is one content line of a carton, in eaches.
type Content struct {
	CatalogItemID string
	GTIN          string
	QtyEaches     int
	Lot           string
	Expiry        string
}

// AddCarton is command AddCarton. SSCC and ParentSSCC are optional; Kind is
// optional (derived from the plan's packing option).
type AddCarton struct {
	ShipmentID   string
	SSCC         string
	ParentSSCC   string
	Kind         string
	Contents     []Content
	GrossWeightG int
	DimsL        int
	DimsW        int
	DimsH        int
}

// Dims is a size in millimetres.
type Dims struct{ L, W, H int }

// NodeInbound is the optional inbound block of a node profile. Zero values and
// nil pointers mean "not declared". MonthlyVolumeDm3 is the node's declared
// monthly inbound volume in dm3 (ADR 0015).
type NodeInbound struct {
	MaxCartonWeightG int
	MaxCartonDims    *Dims
	AcceptsPallets   *bool
	RequiresSscc     *bool
	MonthlyVolumeDm3 int
}

// NodeRegistered is the consumed node-topology NodeRegistered. Operator and
// RegionID are optional in the tolerant decode (older payloads carried them
// for other consumers); the advisory needs them (ADR 0012).
type NodeRegistered struct {
	NodeID   string
	NodeType string
	// Subtype is node-topology's optional subtype (ADR 0024); "" when absent.
	Subtype  string
	Operator string
	RegionID string
}

// NodeProfileDeclared is the consumed NodeOperationalProfileDeclared. Inbound is
// nil when the revision declares no inbound limits.
type NodeProfileDeclared struct {
	NodeID          string
	ProfileRevision int
	Inbound         *NodeInbound
	// FastAssortmentVolumeDm3 is the volume the node declared for its curated
	// fast assortment (ADR 0020); 0 = none.
	FastAssortmentVolumeDm3 int
}

// NodeLifecycle is a consumed NodeActivated, NodeSuspended or NodeRetired.
type NodeLifecycle struct {
	NodeID string
}

// PackagingDeclared is the consumed CatalogItemPackagingDeclared.
type PackagingDeclared struct {
	CatalogItemID string
	Level         string
	GTIN          string
	ChildGTIN     string
	UnitsPerPack  int
	DeclaredAt    time.Time
}

// PackLevelRetired is the consumed CatalogItemPackLevelRetired.
type PackLevelRetired struct {
	CatalogItemID string
	Level         string
	GTIN          string
	RetiredAt     time.Time
}

// ReceiptItem is one counted GTIN of a received carton, in eaches.
type ReceiptItem struct {
	GTIN      string
	QtyEaches int
}

// ReceiptCarton is the vendor's answer for one carton.
type ReceiptCarton struct {
	SSCC            string
	Status          string
	Items           []ReceiptItem
	ComplianceCodes []string
}

// InboundReceipt is the consumed InboundReceiptSubmitted.
type InboundReceipt struct {
	ShipmentID string
	NodeID     string
	ReceivedAt time.Time
	Cartons    []ReceiptCarton
}

// ReleaseLine is one line of a consumed FulfillmentReleasedToNode.
type ReleaseLine struct {
	LineNo        int
	CatalogItemID string
	Quantity      int
	// OrderID is the customer order of the line (ADR 0020); empty when the
	// release carries none.
	OrderID string
	// OwnerRef is the seller whose stock the line takes (ADR 0021); empty
	// when the line is operator-owned.
	OwnerRef string
}

// FulfillmentReleased is the consumed order-sourcing
// FulfillmentReleasedToNode: the lines the network committed to one node.
type FulfillmentReleased struct {
	AssignmentID string
	GroupNo      int
	NodeID       string
	ReleasedAt   time.Time
	Lines        []ReleaseLine
}

// FulfillmentCancelled is the consumed order-sourcing FulfillmentCancelled.
type FulfillmentCancelled struct {
	AssignmentID string
	GroupNo      int
}

// ListingAvailabilityChanged is the consumed offer-availability
// ListingAvailabilityChanged: one listing's declared availability.
type ListingAvailabilityChanged struct {
	ListingID     string
	CatalogItemID string
	NodeID        string
	AvailableQty  int
	AsOf          time.Time
	// OwnerRef is the owning seller of the listing (ADR 0021); empty for an
	// operator-owned listing.
	OwnerRef string
}

// ComputePlacementPlan is command ComputePlacementPlan. CoverDays is 0 when
// the client omitted it (the use case applies the default).
type ComputePlacementPlan struct {
	SellerID      string
	CatalogItemID string
	CoverDays     int
	// Basis is the formula version asked for; empty means the service default
	// (PLACEMENT_BASIS_DEFAULT, else demand-heat-v1; ADR 0019).
	Basis string
}

// CreateCalendarEntry is command CreateDemandCalendarEntry (ADR 0019). The
// dates are UTC calendar dates; RegionID is empty for every region.
type CreateCalendarEntry struct {
	Kind      string
	RegionID  string
	StartDate time.Time
	EndDate   time.Time
	LiftBps   int
}

// ComputeFastAssortmentPlan is command ComputeFastAssortmentPlan (ADR 0020).
// CoverDays is 0 when the client omitted it (the use case applies the default);
// Basis empty means the service default (PLACEMENT_BASIS_DEFAULT).
type ComputeFastAssortmentPlan struct {
	NodeID    string
	CoverDays int
	Basis     string
}
