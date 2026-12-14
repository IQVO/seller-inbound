package kafka

import (
	"os"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// wantPublished is the exact number of event types this context publishes
// (ADR 0004, fifteen since ADR 0025 added InboundShipmentArrivalOverdue).
const wantPublished = 15

// TestTheContractPublishesExactlyFifteenTypes counts the distinct messages of
// every `send` operation of apis/asyncapi.yaml and holds the prose counts of the
// AsyncAPI info, the OpenAPI info and the README to that same number, so a new
// event cannot land without its docs.
func TestTheContractPublishesExactlyFifteenTypes(t *testing.T) {
	raw, err := os.ReadFile("../../../../apis/asyncapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Operations map[string]struct {
			Action   string `yaml:"action"`
			Messages []struct {
				Ref string `yaml:"$ref"`
			} `yaml:"messages"`
		} `yaml:"operations"`
	}
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	published := map[string]bool{}
	for _, op := range spec.Operations {
		if op.Action != "send" {
			continue
		}
		for _, m := range op.Messages {
			published[m.Ref[strings.LastIndex(m.Ref, "/")+1:]] = true
		}
	}
	if len(published) != wantPublished || !published["InboundShipmentArrivalOverdue"] {
		t.Fatalf("asyncapi publishes %d types %v, want %d including InboundShipmentArrivalOverdue", len(published), published, wantPublished)
	}
	for file, phrase := range map[string]string{
		"../../../../apis/asyncapi.yaml": "**Published.** Fifteen types.",
		"../../../../apis/openapi.yaml":  "fifteen types.",
		"../../../../README.md":          "fifteen published",
	} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), phrase) {
			t.Errorf("%s does not say %q", file, phrase)
		}
	}
}
