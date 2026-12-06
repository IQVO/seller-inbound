// Package http is the REST inbound adapter: the seller API of
// apis/openapi.yaml on a chi router, RFC 9457 problem documents for every
// error, and the liveness/readiness endpoints. It has no auth middleware
// (fleet decision; internal/architecture's TestNoAuthMiddlewareReintroduced):
// the seller is named in the request body and the aggregates check it is ACTIVE.
package http

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/riandyrn/otelchi"
	otelchimetric "github.com/riandyrn/otelchi/metric"

	"github.com/claudioed/seller-inbound/internal/adapters/inbound/requestlog"
	"github.com/claudioed/seller-inbound/internal/application/usecases"
)

// Server holds the application service the handlers call.
type Server struct {
	Service *usecases.Service

	// Idempotency wraps every write (the fleet Idempotency-Key middleware,
	// built by cmd/ over the Postgres pool); the shipped binary always sets it,
	// nil (handler unit tests) leaves the routes unwrapped.
	Idempotency func(http.Handler) http.Handler
	// Readiness backs GET /readyz: the drain gate plus the Postgres and Kafka
	// checks (NewReadiness). The shipped binary always builds it with
	// NewReadiness; nil (handler unit tests) means always ready.
	Readiness *Readiness
}

// DefaultServiceName names the server spans and the HTTP metrics when the
// composition root passes no service name.
const DefaultServiceName = "seller-inbound"

// NewRouter builds the chi router for every operation of apis/openapi.yaml. A
// nil logger defaults to slog.Default(); an empty serviceName to
// DefaultServiceName.
//
// Middleware order is the fleet observability standard: RequestID, then otelchi
// (the server span, named after the chi route pattern, so one span name per
// route and not per id), then the request-duration histogram, then
// RequestLogger (it runs inside the span, so its record carries trace_id and
// span_id), then Recoverer. telemetry.Setup must have run before this call:
// otelchimetric binds the global MeterProvider when it is constructed.
func NewRouter(s *Server, logger *slog.Logger, serviceName string) http.Handler {
	if serviceName == "" {
		serviceName = DefaultServiceName
	}
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	// Probe endpoints (/healthz) fire every few seconds per pod; excluding them
	// from otelchi spans and the otelchimetric RED histogram keeps dashboards and
	// traces free of health-check noise.
	r.Use(otelchi.Middleware(serviceName, otelchi.WithChiRoutes(r),
		otelchi.WithFilter(func(r *http.Request) bool { return r.URL.Path != "/healthz" })))
	requestDuration := otelchimetric.NewServerRequestDuration(otelchimetric.NewBaseConfig(serviceName))
	r.Use(func(next http.Handler) http.Handler {
		instrumented := requestDuration(next)
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if req.URL.Path == "/healthz" {
				next.ServeHTTP(w, req)
				return
			}
			instrumented.ServeHTTP(w, req)
		})
	})
	r.Use(requestlog.RequestLogger(logger))
	r.Use(middleware.Recoverer)
	// A NUL (U+0000) in the path, the query or a body is a uniform client
	// error here, never a Postgres 22021 -> 500; it runs before the
	// idempotency middleware so a rejected request never records its key.
	r.Use(rejectNUL)

	r.Get("/healthz", handleHealthz)
	r.Get("/readyz", s.handleReadyz)

	write := func(h http.HandlerFunc) http.Handler {
		if s.Idempotency == nil {
			return h
		}
		return s.Idempotency(h)
	}

	r.Method(http.MethodPost, "/sellers", write(s.handleOnboardSeller))
	r.Method(http.MethodPost, "/sellers/{sellerId}/suspensions", write(s.handleSuspendSeller))
	r.Method(http.MethodPost, "/sellers/{sellerId}/reinstatements", write(s.handleReinstateSeller))
	r.Get("/sellers/{sellerId}/scorecard", s.handleGetScorecard)
	r.Get("/sellers/{sellerId}/capacity-allocations", s.handleCapacityAllocations)
	r.Method(http.MethodPost, "/inbound-plans", write(s.handleCreatePlan))
	r.Method(http.MethodPost, "/inbound-plans/{planId}/confirmations", write(s.handleConfirmPlan))
	r.Method(http.MethodPost, "/inbound-plans/{planId}/cancellations", write(s.handleCancelPlan))
	r.Get("/inbound-plans/{planId}", s.handleGetPlan)
	r.Get("/inbound-plans/{planId}/placement-options", s.handleGetPlacementOptions)
	r.Method(http.MethodPost, "/inbound-plans/{planId}/placement-confirmation", write(s.handleChoosePlacement))
	r.Method(http.MethodPost, "/inbound-plans/{planId}/shipments", write(s.handleCreateShipment))
	r.Method(http.MethodPost, "/inbound-shipments/{shipmentId}/cartons", write(s.handleAddCarton))
	r.Method(http.MethodPost, "/inbound-shipments/{shipmentId}/labels", write(s.handleLabelShipment))
	r.Method(http.MethodPost, "/inbound-shipments/{shipmentId}/dispatches", write(s.handleDispatchShipment))
	r.Method(http.MethodPost, "/placement-plans", write(s.handleComputePlacementPlan))
	r.Get("/placement-plans", s.handleListPlacementPlans)
	r.Get("/placement-plans/{planId}", s.handleGetPlacementPlan)
	r.Method(http.MethodPost, "/placement-plans/{planId}/acceptances", write(s.handleAcceptPlacementPlan))
	r.Method(http.MethodPost, "/demand-calendar-entries", write(s.handleCreateCalendarEntry))
	r.Get("/demand-calendar-entries", s.handleListCalendarEntries)
	r.Method(http.MethodPost, "/demand-calendar-entries/{entryId}/retirements", write(s.handleRetireCalendarEntry))
	r.Get("/demand-forecasts", s.handleListDemandForecasts)
	r.Method(http.MethodPost, "/fast-assortment-plans", write(s.handleComputeFastAssortmentPlan))
	r.Get("/fast-assortment-plans", s.handleListFastAssortmentPlans)
	r.Get("/fast-assortment-plans/{planId}", s.handleGetFastAssortmentPlan)
	r.Get("/fast-assortment-plans/{planId}/coverage", s.handleFastAssortmentCoverage)
	r.Get("/inbound-shipments/{shipmentId}/labels", s.handleGetLabels)
	r.Get("/inbound-shipments/{shipmentId}", s.handleGetShipment)
	return r
}

func handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, statusBody{Status: "ok"})
}
