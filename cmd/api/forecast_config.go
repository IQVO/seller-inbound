package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/claudioed/seller-inbound/internal/domain/placementplan"
)

// loadForecast reads the two opt-in switches of the demand forecast (ADR 0019):
// FORECAST_ENABLED (default false: no refresh loop) and PLACEMENT_BASIS_DEFAULT
// (default demand-heat-v1: today's formula). A value that is not understood is
// a boot error naming the variable, so a typo never silently turns a switch.
func loadForecast(env func(string) string, rt *runtimeEnv) error {
	if raw := strings.TrimSpace(env("FORECAST_ENABLED")); raw != "" {
		on, err := strconv.ParseBool(raw)
		if err != nil {
			return fmt.Errorf("FORECAST_ENABLED: %q is not a boolean (want true or false)", raw)
		}
		rt.forecastEnabled = on
	}
	switch basis := strings.TrimSpace(env("PLACEMENT_BASIS_DEFAULT")); basis {
	case "":
		rt.placementBasis = placementplan.Basis
	case placementplan.Basis, placementplan.BasisForecast:
		rt.placementBasis = basis
	default:
		return fmt.Errorf("PLACEMENT_BASIS_DEFAULT: unknown value %q (want %s or %s)", basis, placementplan.Basis, placementplan.BasisForecast)
	}
	return nil
}
