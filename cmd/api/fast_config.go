package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// loadFastAssortment reads the opt-in settings of the fast assortment advisory
// (ADR 0020): FAST_ASSORTMENT_ENABLED (default false: every node answers
// node-not-fast) and FAST_ASSORTMENT_NODE_VOLUMES ("nodeId=dm3,nodeId=dm3": the
// volume a node declared for its fast assortment until node-topology publishes
// it). A value that is not understood is a boot error naming the variable.
func loadFastAssortment(env func(string) string, rt *runtimeEnv) error {
	if raw := strings.TrimSpace(env("FAST_ASSORTMENT_ENABLED")); raw != "" {
		on, err := strconv.ParseBool(raw)
		if err != nil {
			return fmt.Errorf("FAST_ASSORTMENT_ENABLED: %q is not a boolean (want true or false)", raw)
		}
		rt.fastAssortmentEnabled = on
	}
	volumes, err := parseNodeVolumes(env("FAST_ASSORTMENT_NODE_VOLUMES"))
	rt.fastAssortmentVolumes = volumes
	return err
}

func parseNodeVolumes(raw string) (map[string]int, error) {
	out := map[string]int{}
	for _, pair := range strings.Split(raw, ",") {
		if pair = strings.TrimSpace(pair); pair == "" {
			continue
		}
		id, value, ok := strings.Cut(pair, "=")
		id, value = strings.TrimSpace(id), strings.TrimSpace(value)
		dm3, err := strconv.Atoi(value)
		if !ok || !shared.ValidID(id) || err != nil || dm3 < 1 || dm3 > math.MaxInt32 {
			return nil, fmt.Errorf("FAST_ASSORTMENT_NODE_VOLUMES: %q is not nodeId=dm3 with dm3 in 1..%d", pair, math.MaxInt32)
		}
		if _, dup := out[id]; dup {
			return nil, fmt.Errorf("FAST_ASSORTMENT_NODE_VOLUMES: node %q is declared twice", id)
		}
		out[id] = dm3
	}
	return out, nil
}
