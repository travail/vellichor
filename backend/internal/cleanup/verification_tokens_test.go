package cleanup

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

type fakeDeleter struct {
	calls atomic.Int32
	err   error
}

func (f *fakeDeleter) DeleteExpiredVerificationTokens(ctx context.Context) error {
	f.calls.Add(1)
	return f.err
}

func TestRunVerificationTokens_RunsImmediatelyAndOnInterval(t *testing.T) {
	deleter := &fakeDeleter{}
	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan struct{})
	go func() {
		defer close(done)
		RunVerificationTokens(ctx, deleter, 20*time.Millisecond)
	}()

	// First pass happens immediately, without waiting for the ticker.
	waitForCalls(t, deleter, 1, 200*time.Millisecond)

	// At least one more pass happens on the interval.
	waitForCalls(t, deleter, 2, 500*time.Millisecond)

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("RunVerificationTokens did not return after ctx was cancelled")
	}
}

func TestRunVerificationTokens_StopsOnContextCancel(t *testing.T) {
	deleter := &fakeDeleter{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancelled before the first pass even starts

	done := make(chan struct{})
	go func() {
		defer close(done)
		RunVerificationTokens(ctx, deleter, time.Hour)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("RunVerificationTokens did not return promptly for an already-cancelled ctx")
	}
}

func TestRunVerificationTokens_LogsErrorButKeepsRunning(t *testing.T) {
	deleter := &fakeDeleter{err: errors.New("boom")}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan struct{})
	go func() {
		defer close(done)
		RunVerificationTokens(ctx, deleter, 20*time.Millisecond)
	}()

	waitForCalls(t, deleter, 2, 500*time.Millisecond)
	cancel()
	<-done
}

func waitForCalls(t *testing.T, deleter *fakeDeleter, want int32, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if deleter.calls.Load() >= want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("calls = %d, want >= %d within %s", deleter.calls.Load(), want, timeout)
}
