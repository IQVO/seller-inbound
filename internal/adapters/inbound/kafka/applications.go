package kafka

import (
	"context"
	"log/slog"

	ce "github.com/cloudevents/sdk-go/v2/event"

	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/application/usecases"
)

// partner-onboarding's integration topic and the one type consumed from it
// (ADR 0028), byte-identical to the producer's contract.
const (
	PartnerOnboarding       = "retailnetwork.partner-onboarding.events"
	TypeApplicationApproved = "com.retailnetwork.partner.partner-onboarding.partnerapplication.PartnerApplicationApproved"
)

// applicationApprovedData is the tolerant local copy of the fields relied on.
type applicationApprovedData struct {
	PartnerID string   `json:"partnerId"`
	LegalName string   `json:"legalName"`
	Lanes     []string `json:"lanes"`
}

// ApplicationHandlers maps PartnerApplicationApproved to the policy that
// onboards the seller. Every other type of the topic is ignored.
func ApplicationHandlers(svc *usecases.Service, logger *slog.Logger) map[string]HandlerFunc {
	logger = defaultLogger(logger)
	return map[string]HandlerFunc{
		TypeApplicationApproved: func(ctx context.Context, e ce.Event) error {
			d, err := decodeData[applicationApprovedData](e)
			if err != nil {
				return err
			}
			existed, err := svc.ApplyPartnerApplicationApproved(ctx, e.ID(), requests.PartnerApplicationApproved(d))
			if err != nil {
				return permanent(err)
			}
			if existed {
				logger.WarnContext(ctx, "the approved seller account already exists; it is left unchanged",
					"seller_id", sanitizeLog(d.PartnerID), "event_id", sanitizeLog(e.ID()), "subject", sanitizeLog(e.Subject()))
			}
			return nil
		},
	}
}

// NewApplicationConsumer reads partner-onboarding's topic under groupID
// (APPLICATION_CONSUMER_GROUP). The producer may be deployed after this
// service, so the group joins only once the topic exists (topicWait).
func NewApplicationConsumer(brokers []string, groupID string, svc *usecases.Service, logger *slog.Logger) *Consumer {
	return newLateConsumer("application consumer", brokers, PartnerOnboarding, groupID, ApplicationHandlers(svc, logger), logger)
}
