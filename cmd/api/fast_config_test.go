package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestFastAssortmentDefaultsToOff(t *testing.T) {
	rt, err := loadRuntime(lookup(validEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if rt.fastAssortmentEnabled || len(rt.fastAssortmentVolumes) != 0 {
		t.Fatalf("defaults = %v %v, want off and no declared volume", rt.fastAssortmentEnabled, rt.fastAssortmentVolumes)
	}
}

func TestFastAssortmentSettingsAreRead(t *testing.T) {
	env := validEnv()
	env["FAST_ASSORTMENT_ENABLED"] = "true"
	env["FAST_ASSORTMENT_NODE_VOLUMES"] = " fc-a=5000, fc-b = 120 ,"
	rt, err := loadRuntime(lookup(env))
	if err != nil || !rt.fastAssortmentEnabled || !reflect.DeepEqual(rt.fastAssortmentVolumes, map[string]int{"fc-a": 5000, "fc-b": 120}) {
		t.Fatalf("rt = %+v err = %v", rt, err)
	}
	env["FAST_ASSORTMENT_ENABLED"] = "false"
	if rt, err = loadRuntime(lookup(env)); err != nil || rt.fastAssortmentEnabled {
		t.Fatalf("an explicit false stays off: %+v %v", rt, err)
	}
}

func TestFastAssortmentSettingsRefuseWithTheVariableName(t *testing.T) {
	for name, set := range map[string]map[string]string{
		"FAST_ASSORTMENT_ENABLED":      {"FAST_ASSORTMENT_ENABLED": "maybe"},
		"FAST_ASSORTMENT_NODE_VOLUMES": {"FAST_ASSORTMENT_NODE_VOLUMES": "fc-a"},
	} {
		env := validEnv()
		for k, v := range set {
			env[k] = v
		}
		if _, err := loadRuntime(lookup(env)); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: err = %v, want a refusal naming the variable", name, err)
		}
	}
	for _, bad := range []string{"fc-a=0", "fc-a=-5", "fc-a=x", "=5", "fc-a=5,fc-a=6", "fc-a=2147483648", "bad id=5"} {
		env := validEnv()
		env["FAST_ASSORTMENT_NODE_VOLUMES"] = bad
		if _, err := loadRuntime(lookup(env)); err == nil || !strings.Contains(err.Error(), "FAST_ASSORTMENT_NODE_VOLUMES") {
			t.Errorf("%q: err = %v, want a refusal naming the variable", bad, err)
		}
	}
}
