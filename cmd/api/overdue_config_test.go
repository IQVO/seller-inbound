package main

import (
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

func TestOverdueSettingsRefuseBadValuesWithTheExactMessage(t *testing.T) {
	grace := func(v string) string {
		return `SHIPMENT_ARRIVAL_GRACE: "` + v + `" is not a positive Go duration (e.g. 120h)`
	}
	interval := func(v string) string {
		return `SHIPMENT_OVERDUE_SWEEP_INTERVAL: "` + v + `" is not a Go duration >= 0 (e.g. 15m; 0 turns the sweep off)`
	}
	for _, tc := range []struct{ name, value, want string }{
		{"SHIPMENT_ARRIVAL_GRACE", "soon", grace("soon")},
		{"SHIPMENT_ARRIVAL_GRACE", "0", grace("0")},
		{"SHIPMENT_ARRIVAL_GRACE", "-1h", grace("-1h")},
		{"SHIPMENT_OVERDUE_SWEEP_INTERVAL", "often", interval("often")},
		{"SHIPMENT_OVERDUE_SWEEP_INTERVAL", "-1m", interval("-1m")},
	} {
		env := validEnv()
		env[tc.name] = tc.value
		if _, err := loadRuntime(lookup(env)); err == nil || err.Error() != tc.want {
			t.Fatalf("%s=%q: err %v, want %q", tc.name, tc.value, err, tc.want)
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
