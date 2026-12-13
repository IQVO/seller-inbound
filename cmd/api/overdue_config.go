package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/claudioed/seller-inbound/internal/domain/inboundshipment"
)

// defaultOverdueSweepInterval is how often the overdue sweep runs when
// SHIPMENT_OVERDUE_SWEEP_INTERVAL is unset.
const defaultOverdueSweepInterval = 15 * time.Minute

// loadOverdue reads the overdue sweep settings (ADR 0025):
// SHIPMENT_ARRIVAL_GRACE (Go duration > 0, default 120h) and
// SHIPMENT_OVERDUE_SWEEP_INTERVAL (Go duration >= 0, default 15m, 0 = the sweep
// is off). A value that is not understood is a boot error naming the variable.
func loadOverdue(env func(string) string, rt *runtimeEnv) error {
	rt.arrivalGrace, rt.overdueSweepInterval = inboundshipment.DefaultArrivalGrace, defaultOverdueSweepInterval
	if raw := strings.TrimSpace(env("SHIPMENT_ARRIVAL_GRACE")); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			return fmt.Errorf("SHIPMENT_ARRIVAL_GRACE: %q is not a positive Go duration (e.g. 120h)", raw)
		}
		rt.arrivalGrace = d
	}
	if raw := strings.TrimSpace(env("SHIPMENT_OVERDUE_SWEEP_INTERVAL")); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d < 0 {
			return fmt.Errorf("SHIPMENT_OVERDUE_SWEEP_INTERVAL: %q is not a Go duration >= 0 (e.g. 15m; 0 turns the sweep off)", raw)
		}
		rt.overdueSweepInterval = d
	}
	return nil
}
