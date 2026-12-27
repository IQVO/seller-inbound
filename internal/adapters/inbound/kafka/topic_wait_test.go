package kafka

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"
)

// The topic wait (ADR 0028) ends the moment the topic exists, keeps polling
// with a capped backoff while it does not, and turns a cancelled context into
// the context error. No group may join before it returns.

func scripted(missingPolls int, delays *[]time.Duration) topicWait {
	calls := 0
	return topicWait{
		brokers: []string{"b:9092"}, topic: "t", logger: slog.New(slog.DiscardHandler),
		probe: func(context.Context, []string, string) (bool, error) {
			calls++
			return calls > missingPolls, nil
		},
		sleep: func(_ context.Context, d time.Duration) error {
			*delays = append(*delays, d)
			return nil
		},
	}
}

func TestTopicWaitBacksOffUntilTheTopicAppears(t *testing.T) {
	var delays []time.Duration
	if err := scripted(7, &delays).await(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := []time.Duration{250 * time.Millisecond, 500 * time.Millisecond, time.Second, 2 * time.Second, 4 * time.Second, 5 * time.Second, 5 * time.Second}
	if len(delays) != len(want) {
		t.Fatalf("delays = %v", delays)
	}
	for i := range want {
		if delays[i] != want[i] {
			t.Fatalf("delays = %v, want %v", delays, want)
		}
	}
}

func TestTopicWaitSurvivesProbeErrorsAndReturnsTheContextError(t *testing.T) {
	w := topicWait{
		brokers: []string{"b:9092"}, topic: "t", logger: slog.New(slog.DiscardHandler),
		probe: func(context.Context, []string, string) (bool, error) { return false, errors.New("broker unreachable") },
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if err := w.await(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("await = %v, want the context error (never a hard failure)", err)
	}
}

func TestTheApplicationConsumerJoinsNoGroupWhileItsTopicIsMissing(t *testing.T) {
	c := NewApplicationConsumer([]string{"127.0.0.1:1"}, "g", nil, slog.New(slog.DiscardHandler))
	if c.Reader != nil || c.late == nil || c.late.built != nil || c.Topic != PartnerOnboarding || c.late.cfg.Topic != PartnerOnboarding || c.late.cfg.GroupID != "g" {
		t.Fatalf("a reader was built before Run, or for another topic or group: %+v", c)
	}
	c.late.wait.probe = func(context.Context, []string, string) (bool, error) { return false, nil }
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if err := c.Run(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Run = %v, want the context error", err)
	}
	if c.late.built != nil {
		t.Fatal("a reader was built although the topic never appeared")
	}
	if err := c.Close(); err != nil {
		t.Fatalf("Close = %v", err)
	}
}

func TestALateReaderIsNotBuiltAfterClose(t *testing.T) {
	c := NewApplicationConsumer([]string{"127.0.0.1:1"}, "g", nil, slog.New(slog.DiscardHandler))
	c.late.wait.probe = func(context.Context, []string, string) (bool, error) { return true, nil }
	if err := c.Close(); err != nil {
		t.Fatalf("Close = %v", err)
	}
	if err := c.Run(context.Background()); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run after Close = %v, want context.Canceled", err)
	}
	if c.late.built != nil {
		t.Fatal("Close leaked: a reader was built after it")
	}
}
