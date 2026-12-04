package main

import (
	"fmt"
	"strconv"
	"strings"
)

// loadPlacementOptions reads the opt-in switch of the placement options of an
// inbound plan (ADR 0023): PLACEMENT_OPTIONS_ENABLED, default false (both routes
// answer not-found). A value that is not understood is a boot error naming the
// variable.
func loadPlacementOptions(env func(string) string, rt *runtimeEnv) error {
	raw := strings.TrimSpace(env("PLACEMENT_OPTIONS_ENABLED"))
	if raw == "" {
		return nil
	}
	on, err := strconv.ParseBool(raw)
	if err != nil {
		return fmt.Errorf("PLACEMENT_OPTIONS_ENABLED: %q is not a boolean (want true or false)", raw)
	}
	rt.placementOptionsEnabled = on
	return nil
}
