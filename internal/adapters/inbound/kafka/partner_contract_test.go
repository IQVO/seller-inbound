package kafka_test

import (
	"encoding/json"
	"log/slog"
	"os"
	"regexp"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/claudioed/seller-inbound/internal/adapters/inbound/kafka"
	"github.com/claudioed/seller-inbound/internal/adapters/outbound/memory"
	"github.com/claudioed/seller-inbound/internal/application/usecases"
	"github.com/claudioed/seller-inbound/internal/domain/seller"
)

// pinnedOnboarding is the byte copy of partner-onboarding's AsyncAPI
// (contracts/pinned.json); the pinned-contracts CI job keeps it current.
const pinnedOnboarding = "testdata/partner-onboarding.asyncapi.yaml"

type onboardingSpec struct {
	Channels map[string]struct {
		Address string `yaml:"address"`
	} `yaml:"channels"`
	Components struct {
		Messages map[string]struct {
			Examples []struct {
				Payload map[string]any `yaml:"payload"`
			} `yaml:"examples"`
		} `yaml:"messages"`
		Schemas map[string]struct {
			Required []string `yaml:"required"`
		} `yaml:"schemas"`
	} `yaml:"components"`
}

func loadSpec[T any](t *testing.T, path string) T {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out T
	if err := yaml.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// The producer's own example goes through the real handler and onboards the
// seller: topic, type and the field names read are the producer's.
func TestPinnedPartnerApplicationApprovedOnboardsTheSeller(t *testing.T) {
	spec := loadSpec[onboardingSpec](t, pinnedOnboarding)
	found := false
	for _, c := range spec.Channels {
		found = found || c.Address == kafka.PartnerOnboarding
	}
	if !found {
		t.Fatalf("the producer declares no channel %s", kafka.PartnerOnboarding)
	}
	required := map[string]bool{}
	for _, f := range spec.Components.Schemas["PartnerApplicationApprovedData"].Required {
		required[f] = true
	}
	for _, f := range []string{"partnerId", "legalName", "lanes"} {
		if !required[f] {
			t.Errorf("the producer no longer requires %s", f)
		}
	}
	examples := spec.Components.Messages["PartnerApplicationApproved"].Examples
	if len(examples) == 0 {
		t.Fatal("the producer has no example")
	}
	payload := examples[0].Payload
	if payload["type"] != kafka.TypeApplicationApproved {
		t.Fatalf("type = %v", payload["type"])
	}
	msg, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	store := memory.NewStore()
	svc := usecases.New(usecases.Deps{UoW: store.UnitOfWork(), Sellers: store.Sellers(), Outbox: store.Outbox(),
		Inbox: store.Inbox(), Clock: memory.NewClock(time.Date(2026, 12, 27, 14, 0, 0, 0, time.UTC))}, usecases.Config{})
	quiet := slog.New(slog.DiscardHandler)
	consumer := &kafka.Consumer{Name: "contract", Handlers: kafka.ApplicationHandlers(svc, quiet), Logger: quiet}
	if err := consumer.HandleMessage(t.Context(), msg); err != nil {
		t.Fatal(err)
	}
	data, ok := payload["data"].(map[string]any)
	if !ok {
		t.Fatalf("data = %T", payload["data"])
	}
	id, _ := data["partnerId"].(string)
	got, err := store.Sellers().Get(t.Context(), seller.ID(id))
	if err != nil || got.Snapshot().Name != data["legalName"] {
		t.Fatalf("seller %q: %+v, %v", id, got, err)
	}
}

// The partnerId this repo's AsyncAPI states is partner-onboarding's current
// rule (its ADR 0002): a letter or a digit first, 64 characters at most.
func TestRestatedPartnerIDRuleIsTheProducersCurrentOne(t *testing.T) {
	spec := loadSpec[struct {
		Components struct {
			Schemas map[string]struct {
				AllOf []struct {
					Properties map[string]struct {
						Properties map[string]struct {
							Pattern string `yaml:"pattern"`
						} `yaml:"properties"`
					} `yaml:"properties"`
				} `yaml:"allOf"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}](t, "../../../../apis/asyncapi.yaml")
	parts := spec.Components.Schemas["PartnerApplicationApprovedIn"].AllOf
	if len(parts) != 2 {
		t.Fatalf("allOf parts = %d", len(parts))
	}
	rule := regexp.MustCompile(parts[1].Properties["data"].Properties["partnerId"].Pattern)
	for id, want := range map[string]bool{"a": true, "acme-goods": true, "A.b_c": true, ".acme": false, "_acme": false, "-acme": false} {
		if rule.MatchString(id) != want {
			t.Errorf("rule %s accepts %q = %v, want %v", rule, id, !want, want)
		}
	}
}
