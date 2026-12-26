package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"testing"
	"time"
)

// leakyErr carries values the way a Postgres or HTTP client error does.
func leakyErr() error {
	return fmt.Errorf("load: %w", &url.Error{Op: "Get", URL: "http://upstream/x?token=SECRET-QUERY", Err: errors.New(`bad value "SECRET-VALUE"`)})
}

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	buf := &bytes.Buffer{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return buf
}

func assertRedacted(t *testing.T, logs *bytes.Buffer) {
	t.Helper()
	if logs.Len() == 0 || strings.Contains(logs.String(), "SECRET") {
		t.Fatalf("expected a redacted log line, got %q", logs.String())
	}
}

func TestBackgroundLoopLogIsRedacted(t *testing.T) {
	logs := captureLogs(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	done := make(chan struct{})
	go func() {
		defer close(done)
		runLoop(ctx, slog.Default(), "sweep", time.Millisecond, func(context.Context) (int, error) {
			if calls++; calls > 1 {
				cancel()
			}
			return 0, leakyErr()
		})
	}()
	<-done
	assertRedacted(t, logs)
}
