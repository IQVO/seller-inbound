package network

import (
	"time"

	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// ObservationWindow is the demand window of the placement advisory (ADR 0012):
// the trailing period over which DemandHeatView sums released units. A window
// long enough to smooth a busy day, short enough to react to a trend: 28 days.
const ObservationWindow = 28 * 24 * time.Hour

// Node operators, as node-topology declares them (NodeRegistered.operator).
const (
	OperatorNetwork = "NETWORK"
	OperatorVendor  = "VENDOR"
)

// DemandLine is one order line of one released assignment group: the network
// committed `Quantity` units of `CatalogItemID` to ship from `NodeID`. Lines
// are keyed by (AssignmentID, GroupNo, LineNo): a re-release of the same
// group (a reassignment) REPLACES its lines, so demand lands on exactly the
// node the network last released it to, never twice.
type DemandLine struct {
	AssignmentID  string
	GroupNo       int
	LineNo        int
	NodeID        string
	CatalogItemID string
	Quantity      int
	ReleasedAt    time.Time
	// OrderID is the customer order the line belongs to, as order-sourcing
	// released it; empty for a line recorded before ADR 0020 or released
	// without one. It is the co-occurrence fact of the fast assortment.
	OrderID string
	// OwnerRef is the seller whose stock the line takes (order-sourcing's
	// lines[].ownerRef, ADR 0021); empty when the line is operator-owned or was
	// recorded before the column existed.
	OwnerRef string
}

// DemandRelease is one FulfillmentReleasedToNode event folded into
// DemandHeatView: every line of the group, released to one node at one
// instant. An empty line set is a no-op fold (the event carries none).
type DemandRelease struct {
	AssignmentID string
	GroupNo      int
	NodeID       string
	ReleasedAt   time.Time
	Lines        []ReleaseLine
}

// ReleaseLine is one line of a DemandRelease.
type ReleaseLine struct {
	LineNo        int
	CatalogItemID string
	Quantity      int
	// OrderID is the order of the line (ADR 0020); empty when unknown.
	OrderID string
	// OwnerRef is the seller of the line (ADR 0021); empty when operator-owned.
	OwnerRef string
}

// OrderIDOf keeps a consumed order id only when it is a valid id: the order id
// is a co-occurrence hint, so a value the context cannot hold must never
// dead-letter the release that carries the demand itself.
func OrderIDOf(raw string) string {
	if shared.ValidID(raw) {
		return raw
	}
	return ""
}

// OwnerRefOf keeps a consumed owner only when it is a valid owner reference:
// like the order id it is a hint, so a value the context cannot hold must never
// dead-letter the release that carries the demand itself.
func OwnerRefOf(raw string) string {
	if shared.ValidOwnerRef(raw) {
		return raw
	}
	return ""
}

// Validate checks the release before it is recorded. A release with no lines
// is valid: the projection keeps it as a cancel-by-replacement of an earlier
// release of the same group.
func (r DemandRelease) Validate() error {
	if !shared.ValidID(r.AssignmentID) {
		return shared.Invalid("assignmentId must be a valid id")
	}
	if r.GroupNo < 1 {
		return shared.Invalid("groupNo must be at least 1")
	}
	if !shared.ValidID(r.NodeID) {
		return shared.Invalid("nodeId must be a valid id")
	}
	if r.ReleasedAt.IsZero() {
		return shared.Invalid("releasedAt is required")
	}
	for i, l := range r.Lines {
		if l.LineNo < 1 {
			return shared.Invalid("lines[%d].lineNo must be at least 1", i)
		}
		if !shared.ValidID(l.CatalogItemID) {
			return shared.Invalid("lines[%d].catalogItemId must be a valid id", i)
		}
		if l.Quantity < 1 {
			return shared.Invalid("lines[%d].quantity must be at least 1", i)
		}
	}
	return nil
}

// LinesOf expands the release into its stored demand lines.
func (r DemandRelease) LinesOf() []DemandLine {
	out := make([]DemandLine, 0, len(r.Lines))
	for _, l := range r.Lines {
		out = append(out, DemandLine{AssignmentID: r.AssignmentID, GroupNo: r.GroupNo, LineNo: l.LineNo,
			NodeID: r.NodeID, CatalogItemID: l.CatalogItemID, Quantity: l.Quantity, ReleasedAt: r.ReleasedAt, OrderID: l.OrderID, OwnerRef: l.OwnerRef})
	}
	return out
}

// RegionHeat is one region's demand for one item over the observation
// window: the sum of the live demand lines at the region's nodes, and the
// newest release instant among them.
type RegionHeat struct {
	RegionID       string
	DemandUnits    int
	LastReleasedAt time.Time
}

// NodeAvailability is one node's current declared availability of one item,
// from offer-availability's ListingAvailabilityChanged (ADR 0012). AvailableQty
// is what the listing declared, not what the network counted.
type NodeAvailability struct {
	ListingID     string
	CatalogItemID string
	NodeID        string
	AvailableQty  int
	AsOf          time.Time
	// OwnerRef is the seller that owns the listing (offer-availability's
	// optional ownerRef); empty for operator-owned stock. It is part of the
	// row's key, so two owners of one (item, node) never overwrite each other.
	OwnerRef string
}

// Validate checks the availability row before it is stored.
func (n NodeAvailability) Validate() error {
	if !shared.ValidID(n.ListingID) {
		return shared.Invalid("listingId must be a valid id")
	}
	if !shared.ValidID(n.CatalogItemID) || !shared.ValidID(n.NodeID) {
		return shared.Invalid("catalogItemId and nodeId must be valid ids")
	}
	if n.AvailableQty < 0 {
		return shared.Invalid("availableQty must not be negative")
	}
	if n.AsOf.IsZero() {
		return shared.Invalid("asOf is required")
	}
	if n.OwnerRef != "" && !shared.ValidOwnerRef(n.OwnerRef) {
		return shared.Invalid("ownerRef must be a valid owner reference")
	}
	return nil
}

// SubtypeReserve is the node-topology FULFILLMENT_CENTER subtype of a reserve
// building (node-topology ADR 0022): it holds stock behind the forward nodes
// and is never a placement target (ADR 0024).
const SubtypeReserve = "RESERVE"

// IsPlacementCandidate reports whether the node is a placement target of the
// advisory: an ACTIVE, vendor-operated fulfillment center that is not a
// RESERVE one (ADR 0012, ADR 0024). Seller stock sits at vendor nodes;
// network-operated buildings, non-FC types and reserve buildings are not where
// a seller's forward inbound belongs. An empty or unknown subtype is a candidate.
func (n Node) IsPlacementCandidate() bool {
	return n.Type == TypeFulfillmentCenter && n.Status == NodeActive && n.Operator == OperatorVendor && n.Subtype != SubtypeReserve
}
