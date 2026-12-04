package main

import (
	"strings"
	"testing"
)

func TestForecastSwitchesDefaultToToday(t *testing.T) {
	rt, err := loadRuntime(lookup(validEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if rt.forecastEnabled || rt.placementBasis != "demand-heat-v1" {
		t.Fatalf("defaults = enabled %v basis %q, want off and demand-heat-v1", rt.forecastEnabled, rt.placementBasis)
	}
}

func TestForecastSwitchesAreRead(t *testing.T) {
	env := validEnv()
	env["FORECAST_ENABLED"], env["PLACEMENT_BASIS_DEFAULT"] = "true", "demand-forecast-v1"
	rt, err := loadRuntime(lookup(env))
	if err != nil || !rt.forecastEnabled || rt.placementBasis != "demand-forecast-v1" {
		t.Fatalf("rt = %+v err = %v", rt, err)
	}
	env["FORECAST_ENABLED"] = "false"
	if rt, err = loadRuntime(lookup(env)); err != nil || rt.forecastEnabled {
		t.Fatalf("an explicit false stays off: %+v %v", rt, err)
	}
}

func TestForecastSwitchesRefuseWithTheVariableName(t *testing.T) {
	for name, set := range map[string]map[string]string{
		"FORECAST_ENABLED":        {"FORECAST_ENABLED": "yes please"},
		"PLACEMENT_BASIS_DEFAULT": {"PLACEMENT_BASIS_DEFAULT": "magic-v9"},
	} {
		env := validEnv()
		for k, v := range set {
			env[k] = v
		}
		if _, err := loadRuntime(lookup(env)); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: err = %v, want a refusal naming the variable", name, err)
		}
	}
}
