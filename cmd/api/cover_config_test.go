package main

import (
	"strings"
	"testing"
)

func TestCoverDefaultsToOffAndTwentyEightDays(t *testing.T) {
	rt, err := loadRuntime(lookup(validEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if rt.coverEnabled || rt.lowCoverDays != 28 {
		t.Fatalf("defaults = enabled %v days %d, want off and 28", rt.coverEnabled, rt.lowCoverDays)
	}
}

func TestCoverSettingsAreRead(t *testing.T) {
	env := validEnv()
	env["COVER_ENABLED"], env["LOW_COVER_DAYS"] = "true", " 14 "
	rt, err := loadRuntime(lookup(env))
	if err != nil || !rt.coverEnabled || rt.lowCoverDays != 14 {
		t.Fatalf("rt = %+v err = %v", rt, err)
	}
}

func TestCoverSettingsRefuseWithTheVariableName(t *testing.T) {
	for name, value := range map[string]string{
		"COVER_ENABLED":  "maybe",
		"LOW_COVER_DAYS": "soon",
	} {
		env := validEnv()
		env[name] = value
		if _, err := loadRuntime(lookup(env)); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s=%q: err = %v, want a refusal naming the variable", name, value, err)
		}
	}
	for _, days := range []string{"0", "-1", "366"} {
		env := validEnv()
		env["LOW_COVER_DAYS"] = days
		if _, err := loadRuntime(lookup(env)); err == nil || !strings.Contains(err.Error(), "LOW_COVER_DAYS") {
			t.Errorf("LOW_COVER_DAYS=%s: err = %v, want a refusal", days, err)
		}
	}
}
