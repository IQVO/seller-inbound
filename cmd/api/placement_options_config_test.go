package main

import (
	"strings"
	"testing"
)

func TestPlacementOptionsAreOffByDefault(t *testing.T) {
	rt, err := loadRuntime(lookup(validEnv()))
	if err != nil || rt.placementOptionsEnabled {
		t.Fatalf("rt = %+v err = %v, want off", rt, err)
	}
}

func TestPlacementOptionsSwitchIsRead(t *testing.T) {
	env := validEnv()
	env["PLACEMENT_OPTIONS_ENABLED"] = " true "
	rt, err := loadRuntime(lookup(env))
	if err != nil || !rt.placementOptionsEnabled {
		t.Fatalf("rt = %+v err = %v", rt, err)
	}
}

func TestPlacementOptionsSwitchRefusesWithTheVariableName(t *testing.T) {
	env := validEnv()
	env["PLACEMENT_OPTIONS_ENABLED"] = "maybe"
	if _, err := loadRuntime(lookup(env)); err == nil || !strings.Contains(err.Error(), "PLACEMENT_OPTIONS_ENABLED") {
		t.Fatalf("err = %v, want a refusal naming the variable", err)
	}
}
