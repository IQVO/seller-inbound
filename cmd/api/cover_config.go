package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/claudioed/seller-inbound/internal/domain/cover"
)

// maxLowCoverDays bounds LOW_COVER_DAYS: a threshold past a year is a typo.
const maxLowCoverDays = 365

// loadCover reads the opt-in settings of the days-of-supply signal (ADR 0021):
// COVER_ENABLED (default false: no job, no event, scorecard cover fields 0) and
// LOW_COVER_DAYS (default 28). A value that is not understood is a boot error
// naming the variable.
func loadCover(env func(string) string, rt *runtimeEnv) error {
	if raw := strings.TrimSpace(env("COVER_ENABLED")); raw != "" {
		on, err := strconv.ParseBool(raw)
		if err != nil {
			return fmt.Errorf("COVER_ENABLED: %q is not a boolean (want true or false)", raw)
		}
		rt.coverEnabled = on
	}
	rt.lowCoverDays = cover.DefaultThresholdDays
	if raw := strings.TrimSpace(env("LOW_COVER_DAYS")); raw != "" {
		days, err := strconv.Atoi(raw)
		if err != nil || days < 1 || days > maxLowCoverDays {
			return fmt.Errorf("LOW_COVER_DAYS: %q is not a number of days in 1..%d", raw, maxLowCoverDays)
		}
		rt.lowCoverDays = days
	}
	return nil
}
