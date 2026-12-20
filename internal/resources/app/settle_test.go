// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// seq returns a getter that reports the given states in turn, repeating the
// last one, and counts the calls.
func seq(states ...string) (func(context.Context) (*appAPI, error), *int) {
	calls := 0
	return func(context.Context) (*appAPI, error) {
		i := calls
		if i >= len(states) {
			i = len(states) - 1
		}
		calls++
		return &appAPI{State: states[i]}, nil
	}, &calls
}

const (
	tInterval = 2 * time.Millisecond
	tStable   = 20 * time.Millisecond
	tTimeout  = 2 * time.Second
)

func TestSettleApp(t *testing.T) {
	ctx := context.Background()
	// The sequences follow what a crash-looping container looks like on each
	// version (measured): 25.10 STOPPED between short RUNNING flashes, 27.0
	// and 28.0 CRASHED between them.
	for _, tc := range []struct {
		name        string
		states      []string
		wantRunning bool
		final       string
		minCalls    int // the wait must have read at least this often
		maxCalls    int // and at most this often (0: no bound)
	}{
		{"deploying then running", []string{"DEPLOYING", "DEPLOYING", "RUNNING"}, true, "RUNNING", 3, 0},
		{"28.0/27.0 crash loop", []string{"CRASHED", "RUNNING", "CRASHED", "RUNNING", "CRASHED", "RUNNING"}, true, "RUNNING", 6, 0},
		{"25.10 crash loop", []string{"STOPPED", "RUNNING", "STOPPED", "RUNNING"}, true, "RUNNING", 4, 0},
		// running = false: only DEPLOYING is waited through.
		{"not wanted, crashed", []string{"CRASHED", "RUNNING"}, false, "CRASHED", 1, 1},
		{"not wanted, deploying then stopped", []string{"DEPLOYING", "STOPPED"}, false, "STOPPED", 2, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			get, calls := seq(tc.states...)
			start := time.Now()
			api, err := settleApp(ctx, get, tc.wantRunning, tTimeout, tInterval, tStable)
			if err != nil {
				t.Fatalf("settleApp: %v", err)
			}
			if api.State != tc.final {
				t.Errorf("final state = %s, want %s", api.State, tc.final)
			}
			if *calls < tc.minCalls || (tc.maxCalls > 0 && *calls > tc.maxCalls) {
				t.Errorf("polled %d times, want between %d and %d", *calls, tc.minCalls, tc.maxCalls)
			}
			if tc.wantRunning && time.Since(start) < tStable {
				t.Errorf("returned after %s, before RUNNING held for %s", time.Since(start), tStable)
			}
		})
	}
}

// A RUNNING flash shorter than the stable period does not end the wait: the
// app is read again after it and the flash is forgotten.
func TestSettleAppIgnoresShortRunning(t *testing.T) {
	calls := 0
	get := func(context.Context) (*appAPI, error) {
		calls++
		if calls == 2 { // one RUNNING read between crashes
			return &appAPI{State: "RUNNING"}, nil
		}
		if calls < 10 {
			return &appAPI{State: "CRASHED"}, nil
		}
		return &appAPI{State: "RUNNING"}, nil
	}
	api, err := settleApp(context.Background(), get, true, tTimeout, tInterval, tStable)
	if err != nil || api.State != "RUNNING" {
		t.Fatalf("settleApp = %v, %v", api, err)
	}
	if calls < 10 {
		t.Errorf("returned after %d reads, on the short RUNNING flash", calls)
	}
}

func TestSettleAppDeadline(t *testing.T) {
	get, _ := seq("CRASHED")
	start := time.Now()
	api, err := settleApp(context.Background(), get, true, 30*time.Millisecond, tInterval, tStable)
	if err != nil {
		t.Fatalf("settleApp: %v", err)
	}
	if api.State != "CRASHED" {
		t.Errorf("an app still crashed at the deadline must be returned as read, got %s", api.State)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("waited %s past a 30ms deadline", d)
	}
}

func TestSettleAppErrorsAndCancel(t *testing.T) {
	boom := errors.New("boom")
	_, err := settleApp(context.Background(), func(context.Context) (*appAPI, error) { return nil, boom }, true, time.Second, time.Millisecond, tStable)
	if !errors.Is(err, boom) {
		t.Errorf("a read error must be returned at once, got %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	get, _ := seq("CRASHED")
	cancel()
	if _, err := settleApp(ctx, get, true, time.Minute, time.Second, tStable); !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled context must end the wait, got %v", err)
	}
}

func TestNotRunningError(t *testing.T) {
	summary, detail := notRunningError("repro", "CRASHED", "update")
	if summary != "App not running after update" {
		t.Errorf("summary = %q", summary)
	}
	for _, want := range []string{`"repro"`, "CRASHED", "running = true", "update succeeded"} {
		if !strings.Contains(detail, want) {
			t.Errorf("detail lacks %q: %s", want, detail)
		}
	}
}
