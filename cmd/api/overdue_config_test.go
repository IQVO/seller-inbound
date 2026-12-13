package main

import (
	"strings"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/usecases"
)

func TestOverdueSettingsDefaultAndParse(t *testing.T) {
	env := validEnv()
	rt, err := loadRuntime(lookup(env))
	if err != nil || rt.arrivalGrace != 120*time.Hour || rt.overdueSweepInterval != 15*time.Minute {
		t.Fatalf("defaults = grace %v interval %v err %v, want 120h and 15m", rt.arrivalGrace, rt.overdueSweepInterval, err)
	}
	env["SHIPMENT_ARRIVAL_GRACE"], env["SHIPMENT_OVERDUE_SWEEP_INTERVAL"] = "72h", "0"
	if rt, err = loadRuntime(lookup(env)); err != nil || rt.arrivalGrace != 72*time.Hour || rt.overdueSweepInterval != 0 {
		t.Fatalf("set = grace %v interval %v err %v", rt.arrivalGrace, rt.overdueSweepInterval, err)
	}
}

func TestOverdueSettingsRefuseBadValues(t *testing.T) {
	for name, bad := range map[string][]string{
		"SHIPMENT_ARRIVAL_GRACE":          {"soon", "0", "-1h"},
		"SHIPMENT_OVERDUE_SWEEP_INTERVAL": {"often", "-1m"},
	} {
		for _, v := range bad {
			env := validEnv()
			env[name] = v
			if _, err := loadRuntime(lookup(env)); err == nil || !strings.Contains(err.Error(), name) {
				t.Fatalf("%s=%q: err %v, want a boot error naming it", name, v, err)
			}
		}
	}
}

func TestOverdueSweepIsWiredInTheBackgroundLoops(t *testing.T) {
	svc := usecases.New(usecases.Deps{}, usecases.Config{})
	loops := optionalLoops(runtimeEnv{overdueSweepInterval: 7 * time.Minute}, svc)
	if len(loops) != 1 || loops[0].name != "arrival overdue" || loops[0].interval != 7*time.Minute || loops[0].fn == nil {
		t.Fatalf("loops = %+v, want the arrival overdue sweep every 7m", loops)
	}
	if loops := optionalLoops(runtimeEnv{}, svc); len(loops) != 0 {
		t.Fatalf("interval 0 still wires %d loops", len(loops))
	}
	all := optionalLoops(runtimeEnv{forecastEnabled: true, coverEnabled: true, overdueSweepInterval: time.Minute}, svc)
	if len(all) != 3 {
		t.Fatalf("all on = %d loops, want 3", len(all))
	}
}
