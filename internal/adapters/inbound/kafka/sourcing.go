package kafka

import (
	"context"
	"log/slog"

	ce "github.com/cloudevents/sdk-go/v2/event"

	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/application/usecases"
)

type releaseLineData struct {
	CatalogItemID string `json:"catalogItemId"`
	ListingID     string `json:"listingId"`
	Quantity      int    `json:"quantity"`
	// AssignmentID names the member of a merged release the line belongs to
	// (optional; absent on a plain release).
	AssignmentID string `json:"assignmentId"`
	// OwnerRef is the seller whose stock the line takes (optional; omitted
	// when the line is operator-owned, ADR 0021).
	OwnerRef string `json:"ownerRef"`
}

// releaseMemberData is one member of a merged release: its own order.
type releaseMemberData struct {
	AssignmentID string `json:"assignmentId"`
	OrderID      string `json:"orderId"`
}

type releasedToNodeData struct {
	AssignmentID string            `json:"assignmentId"`
	GroupNo      int               `json:"groupNo"`
	NodeID       string            `json:"nodeId"`
	Lines        []releaseLineData `json:"lines"`
	// OrderID is the order of a plain release; Members carry the orders of a
	// merged one (ADR 0020). Both are optional: a release without them still
	// counts as demand, it only adds no co-occurrence fact.
	OrderID string              `json:"orderId"`
	Members []releaseMemberData `json:"members"`
	// ReleasedAt is not on the producer's payload; the envelope time is the
	// release instant this context relies on.
}

type fulfilCancelledData struct {
	AssignmentID string `json:"assignmentId"`
	GroupNo      int    `json:"groupNo"`
}

// orderOf answers the order a line belongs to: its member's order on a merged
// release, else the release's own order.
func (d releasedToNodeData) orderOf(l releaseLineData) string {
	for _, m := range d.Members {
		if m.AssignmentID == l.AssignmentID && l.AssignmentID != "" {
			return m.OrderID
		}
	}
	return d.OrderID
}

// SourcingHandlers maps order-sourcing's release and cancel events to the
// demand half of DemandHeatView (ADR 0012). The release instant is the
// CloudEvents time (the payload carries none).
func SourcingHandlers(svc *usecases.Service) map[string]HandlerFunc {
	return map[string]HandlerFunc{
		TypeReleasedToNode: func(ctx context.Context, e ce.Event) error {
			d, err := decodeData[releasedToNodeData](e)
			if err != nil {
				return err
			}
			in := requests.FulfillmentReleased{AssignmentID: d.AssignmentID, GroupNo: d.GroupNo,
				NodeID: d.NodeID, ReleasedAt: e.Time()}
			for i, l := range d.Lines {
				in.Lines = append(in.Lines, requests.ReleaseLine{LineNo: i + 1, CatalogItemID: l.CatalogItemID,
					Quantity: l.Quantity, OrderID: d.orderOf(l), OwnerRef: l.OwnerRef})
			}
			return permanent(svc.ApplyFulfillmentReleased(ctx, e.ID(), in))
		},
		TypeFulfilCancelled: func(ctx context.Context, e ce.Event) error {
			d, err := decodeData[fulfilCancelledData](e)
			if err != nil {
				return err
			}
			return permanent(svc.ApplyFulfillmentCancelled(ctx, e.ID(),
				requests.FulfillmentCancelled{AssignmentID: d.AssignmentID, GroupNo: d.GroupNo}))
		},
	}
}

// NewSourcingConsumer reads order-sourcing's topic under groupID (SOURCING_CONSUMER_GROUP, ADR 0012).
func NewSourcingConsumer(brokers []string, groupID string, svc *usecases.Service, logger *slog.Logger) *Consumer {
	return newConsumer("sourcing consumer", brokers, OrderSourcing, groupID, SourcingHandlers(svc), logger)
}
