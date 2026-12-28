package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/errdesc"

	inboundhttp "github.com/claudioed/seller-inbound/internal/adapters/inbound/http"
	inboundkafka "github.com/claudioed/seller-inbound/internal/adapters/inbound/kafka"
	outboundkafka "github.com/claudioed/seller-inbound/internal/adapters/outbound/kafka"
	outboxrelay "github.com/claudioed/seller-inbound/internal/adapters/outbound/outbox"
	"github.com/claudioed/seller-inbound/internal/adapters/outbound/postgres"
	"github.com/claudioed/seller-inbound/internal/application/usecases"
)

// worker is a started background loop and the channel closed once it returned.
type worker struct {
	name string
	done chan struct{}
}

// startBackground starts the five consumers and the retention loop, plus the
// optional loops the settings turn on (optionalLoops). The
// consumers and the retention loop are always on; the readers dial lazily inside Run, so a broker outage never
// blocks boot.
func startBackground(ad adapters, rt runtimeEnv, svc *usecases.Service, logger *slog.Logger) ([]*worker, func()) {
	ctx, stop := context.WithCancel(context.Background())
	var (
		workers []*worker
		closers []func() error
	)
	consumers := []*inboundkafka.Consumer{
		inboundkafka.NewNodeConsumer(rt.brokers, rt.groups["NODE_CONSUMER_GROUP"], svc, logger),
		inboundkafka.NewCatalogConsumer(rt.brokers, rt.groups["CATALOG_CONSUMER_GROUP"], svc, logger),
		inboundkafka.NewReceiptConsumer(rt.brokers, rt.groups["RECEIPT_CONSUMER_GROUP"], svc, logger),
		inboundkafka.NewSourcingConsumer(rt.brokers, rt.groups["SOURCING_CONSUMER_GROUP"], svc, logger),
		inboundkafka.NewApplicationConsumer(rt.brokers, rt.groups["APPLICATION_CONSUMER_GROUP"], svc, logger),
	}
	for _, c := range consumers {
		w := &worker{name: c.Name, done: make(chan struct{})}
		workers = append(workers, w)
		closers = append(closers, c.Close)
		go func() {
			defer close(w.done)
			logger.Info("consumer running", "consumer", c.Name, "topic", c.Topic, "brokers", rt.brokers)
			if err := c.Run(ctx); !errors.Is(err, context.Canceled) {
				logger.Error("consumer stopped", "consumer", c.Name, "error", errdesc.Safe(err))
			}
		}()
	}
	retentionLoop := &worker{name: "retention sweeper", done: make(chan struct{})}
	workers = append(workers, retentionLoop)
	go func() {
		defer close(retentionLoop.done)
		runLoop(ctx, logger, retentionLoop.name, retentionSweep, func(ctx context.Context) (int, error) {
			return postgres.PurgeIdempotencyKeys(ctx, ad.pool, time.Now().Add(-inboundhttp.IdempotencyTTL))
		})
	}()
	workers = append(workers, startOptionalLoops(ctx, logger, rt, svc)...)
	return workers, func() {
		stop()
		for _, closeFn := range closers {
			_ = closeFn()
		}
	}
}

// startOptionalLoops starts every loop optionalLoops turns on and returns
// their workers; each stops when ctx is cancelled.
func startOptionalLoops(ctx context.Context, logger *slog.Logger, rt runtimeEnv, svc *usecases.Service) []*worker {
	var workers []*worker
	for _, l := range optionalLoops(rt, svc) {
		w := &worker{name: l.name, done: make(chan struct{})}
		workers = append(workers, w)
		go func() {
			defer close(w.done)
			runLoop(ctx, logger, l.name, l.interval, l.fn)
		}()
	}
	return workers
}

// loopSpec is one optional background loop: its name, tick and pass.
type loopSpec struct {
	name     string
	interval time.Duration
	fn       func(context.Context) (int, error)
}

// optionalLoops are the loops the settings turn on: the forecast job
// (FORECAST_ENABLED, ADR 0019), the days-of-supply job (COVER_ENABLED,
// ADR 0021) and the arrival overdue sweep (SHIPMENT_OVERDUE_SWEEP_INTERVAL
// > 0, ADR 0025).
func optionalLoops(rt runtimeEnv, svc *usecases.Service) []loopSpec {
	var out []loopSpec
	if rt.forecastEnabled {
		out = append(out, loopSpec{"demand forecast", forecastTick, forecastPass(svc)})
	}
	if rt.coverEnabled {
		out = append(out, loopSpec{"days of supply", forecastTick, coverPass(svc)})
	}
	if rt.overdueSweepInterval > 0 {
		out = append(out, loopSpec{"arrival overdue", rt.overdueSweepInterval, overduePass(svc)})
	}
	return out
}

// overduePass adapts one overdue sweep to a loop body: the count it reports
// is the shipments flagged.
func overduePass(svc *usecases.Service) func(context.Context) (int, error) {
	return func(ctx context.Context) (int, error) {
		out, err := svc.FlagOverdueShipments(ctx)
		return out.Flagged, err
	}
}

// forecastTick is how often the forecast job wakes up. The pass itself runs at
// most once per UTC day (ADR 0019), so a short tick only bounds the delay after
// a restart or a failed pass.
const forecastTick = time.Hour

// forecastPass adapts one forecast pass to a loop body: the count it reports
// is the rows written plus the scores recorded.
func forecastPass(svc *usecases.Service) func(context.Context) (int, error) {
	return func(ctx context.Context) (int, error) {
		out, err := svc.RefreshForecast(ctx)
		return out.Rows + out.Scores, err
	}
}

// coverPass adapts one days-of-supply pass to a loop body: the count it
// reports is the items assessed. The pass itself runs at most once per UTC day
// (ADR 0021), so the hourly tick only bounds the delay after a restart.
func coverPass(svc *usecases.Service) func(context.Context) (int, error) {
	return func(ctx context.Context) (int, error) {
		out, err := svc.RefreshCover(ctx)
		return out.Assessed, err
	}
}

// runLoop calls fn at once and then every interval until ctx ends. A failed
// pass is logged and retried at the next tick: the loops are idempotent.
func runLoop(ctx context.Context, logger *slog.Logger, name string, interval time.Duration, fn func(context.Context) (int, error)) {
	logger.Info("loop running", "loop", name, "interval", interval.String())
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		switch n, err := fn(ctx); {
		case err != nil && ctx.Err() == nil:
			logger.Error("loop pass failed", "loop", name, "error", sanitizeErr(err))
		case n > 0:
			logger.Info("loop pass done", "loop", name, "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// startOutboxRelay starts the always-on relay goroutine over the Kafka sink.
// Kafka is dialled lazily on the first send, never here.
func startOutboxRelay(store outboxrelay.Store, brokers []string, logger *slog.Logger) (*worker, func(), error) {
	if len(brokers) == 0 {
		return nil, nil, errMissingBrokers
	}
	kafkaSink := outboundkafka.NewRelaySink(brokers)
	closeSink := func() {
		if err := kafkaSink.Close(); err != nil {
			logger.Error("kafka relay sink close failed", "error", errdesc.Safe(err))
		}
	}
	interval := parseRelayInterval(os.Getenv("OUTBOX_RELAY_INTERVAL"), logger)
	maxAttempts := outboxMaxAttempts(os.Getenv("OUTBOX_MAX_ATTEMPTS"), logger)
	relay := outboxrelay.NewRelay(store, kafkaSink, logger, outboxrelay.WithInterval(interval), outboxrelay.WithMaxAttempts(maxAttempts))

	ctx, stop := context.WithCancel(context.Background())
	w := &worker{name: "outbox-relay", done: make(chan struct{})}
	go func() {
		defer close(w.done)
		defer closeSink()
		logger.Info("outbox relay running", "publisher", "kafka", "interval", interval, "max_attempts", maxAttempts, "topic", outboundkafka.TopicEvents)
		if err := relay.Run(ctx); !errors.Is(err, context.Canceled) {
			logger.Error("outbox relay stopped", "error", errdesc.Safe(err))
		}
	}()
	return w, stop, nil
}
