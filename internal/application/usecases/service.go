// Package usecases holds the application services: one method per command and
// query of the model and per REST operation, plus the consumers' policies.
// They orchestrate domain aggregates through ports; they perform no I/O of
// their own. Every command runs in ONE unit of work that saves the aggregates
// and appends their events to the outbox (and, for a consumer, claims the
// CloudEvents id in the inbox).
package usecases

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/domain/inboundshipment"
)

// Config tunes the service.
type Config struct {
	Logger *slog.Logger
	// SsccIssueAttempts is how many times an issued SSCC that collides with one a
	// seller supplied is re-issued before giving up. Default 5.
	SsccIssueAttempts int
	// PlacementBasisDefault is the basis of a compute command that names none
	// (PLACEMENT_BASIS_DEFAULT; empty = demand-heat-v1, ADR 0019).
	PlacementBasisDefault string
	// FastAssortmentEnabled turns the fast assortment advisory on
	// (FAST_ASSORTMENT_ENABLED; default off: every node answers node-not-fast,
	// ADR 0020).
	FastAssortmentEnabled bool
	// FastAssortmentVolumes declares the fast assortment volume (dm3) of a node
	// inside this context (FAST_ASSORTMENT_NODE_VOLUMES) until node-topology
	// carries the field; the node's own declaration wins.
	FastAssortmentVolumes map[string]int
	// CoverEnabled turns the days-of-supply job and the scorecard cover
	// measure on (COVER_ENABLED; default off, ADR 0021). LowCoverDays is the
	// threshold T (LOW_COVER_DAYS; 0 = 28).
	CoverEnabled bool
	LowCoverDays int
	// PlacementOptionsEnabled turns the placement options of an inbound plan
	// on (PLACEMENT_OPTIONS_ENABLED; default off: both routes answer not-found,
	// ADR 0023).
	PlacementOptionsEnabled bool
	// ArrivalGrace is how long a SHIPPED shipment may stay in transit before
	// its arrival is overdue (SHIPMENT_ARRIVAL_GRACE; 0 = 120h, ADR 0025).
	// OverdueSweepPage bounds one overdue pass (0 = DefaultOverdueSweepPage).
	ArrivalGrace     time.Duration
	OverdueSweepPage int
	// ReceiptStallGrace is how long a RECEIVING shipment may go without
	// receiving progress before its receipt is flagged stalled
	// (SHIPMENT_RECEIPT_STALL_GRACE; 0 = 48h, ADR 0026).
	ReceiptStallGrace time.Duration
}

// DefaultSsccIssueAttempts is the default of Config.SsccIssueAttempts.
const DefaultSsccIssueAttempts = 5

// Deps are the out ports the service needs.
type Deps struct {
	UoW       ports.UnitOfWork
	Sellers   ports.SellerRepository
	Plans     ports.PlanRepository
	Shipments ports.ShipmentRepository
	Nodes     ports.NodeViewRepository
	Scorecard ports.ScorecardFacts
	Capacity  ports.CapacityAllocations
	Packaging ports.PackagingViewRepository
	// Items is the local copy of known catalogue items (ADR 0029).
	Items          ports.CatalogItems
	DemandHeat     ports.DemandHeatView
	Listings       ports.ListingView
	PlacementPlans ports.PlacementPlanRepository
	Outbox         ports.EventOutbox
	Inbox          ports.ProcessedEvents
	Clock          ports.Clock
	IDs            ports.IDGenerator
	SSCC           ports.SsccIssuer
	// Calendar and Forecasts back the demand forecast (ADR 0019).
	Calendar  ports.DemandCalendar
	Forecasts ports.ForecastStore
	// FastPlans and Assortment back the fast assortment advisory (ADR 0020).
	// A nil Assortment skips the item-volume write of CreateInboundPlan.
	FastPlans  ports.FastAssortmentPlans
	Assortment ports.AssortmentFacts
	// Cover backs the days-of-supply signal (ADR 0021); nil records and
	// assesses nothing.
	Cover ports.SellerCover
	// Metrics is the Tier 2 business counter; nil is a no-op.
	Metrics ports.ShipmentMetrics
}

// Service is the application service of seller-inbound.
type Service struct {
	d   Deps
	cfg Config
	// overdue and stalled are the rotating cursors of the overdue sweep's two
	// pages (in transit, ADR 0025; receipt stalled, ADR 0026).
	overdue overdueCursor
	stalled overdueCursor
}

// New builds the service, filling the Config defaults.
func New(d Deps, cfg Config) *Service {
	if cfg.SsccIssueAttempts <= 0 {
		cfg.SsccIssueAttempts = DefaultSsccIssueAttempts
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.ArrivalGrace <= 0 {
		cfg.ArrivalGrace = inboundshipment.DefaultArrivalGrace
	}
	if cfg.ReceiptStallGrace <= 0 {
		cfg.ReceiptStallGrace = inboundshipment.DefaultReceiptStallGrace
	}
	if cfg.OverdueSweepPage <= 0 {
		cfg.OverdueSweepPage = DefaultOverdueSweepPage
	}
	return &Service{d: d, cfg: cfg}
}

// atomically runs fn in one unit of work and re-runs the whole unit once when
// a save lost an optimistic-concurrency race (the caller re-reads and retries).
func (s *Service) atomically(ctx context.Context, fn func(ctx context.Context) error) error {
	err := s.d.UoW.Do(ctx, fn)
	if errors.Is(err, ports.ErrConcurrentUpdate) {
		err = s.d.UoW.Do(ctx, fn)
	}
	return err
}

// consume is the inbox wrapper of every consumer policy: claim the event id,
// run fn, commit both together. A duplicate id is skipped.
func (s *Service) consume(ctx context.Context, eventID, eventType string, fn func(ctx context.Context) error) error {
	return s.atomically(ctx, func(ctx context.Context) error {
		first, err := s.d.Inbox.Claim(ctx, eventID, eventType, s.d.Clock.Now())
		if err != nil {
			return err
		}
		if !first {
			return nil
		}
		return fn(ctx)
	})
}
