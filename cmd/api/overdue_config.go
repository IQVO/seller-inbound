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

// loadOverdue reads the overdue sweep settings: SHIPMENT_ARRIVAL_GRACE (Go
// duration > 0, default 120h, ADR 0025), SHIPMENT_RECEIPT_STALL_GRACE (Go
// duration > 0, default 48h, ADR 0026) and SHIPMENT_OVERDUE_SWEEP_INTERVAL (Go
// duration >= 0, default 15m, 0 = the sweep is off). A value that is not
// understood is a boot error naming the variable.
func loadOverdue(env func(string) string, rt *runtimeEnv) error {
	var err error
	if rt.arrivalGrace, err = positiveDuration("SHIPMENT_ARRIVAL_GRACE", env("SHIPMENT_ARRIVAL_GRACE"), "120h", inboundshipment.DefaultArrivalGrace); err != nil {
		return err
	}
	if rt.receiptStallGrace, err = positiveDuration("SHIPMENT_RECEIPT_STALL_GRACE", env("SHIPMENT_RECEIPT_STALL_GRACE"), "48h", inboundshipment.DefaultReceiptStallGrace); err != nil {
		return err
	}
	rt.overdueSweepInterval = defaultOverdueSweepInterval
	if raw := strings.TrimSpace(env("SHIPMENT_OVERDUE_SWEEP_INTERVAL")); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d < 0 {
			return fmt.Errorf("SHIPMENT_OVERDUE_SWEEP_INTERVAL: %q is not a Go duration >= 0 (e.g. 15m; 0 turns the sweep off)", raw)
		}
		rt.overdueSweepInterval = d
	}
	return nil
}

// positiveDuration reads the value of the variable name as a Go duration > 0, def when unset.
func positiveDuration(name, value, example string, def time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return def, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s: %q is not a positive Go duration (e.g. %s)", name, raw, example)
	}
	return d, nil
}
