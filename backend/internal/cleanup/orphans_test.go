package cleanup

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeOrphanDeleter struct {
	pageCalls atomic.Int32
	tagCalls  atomic.Int32
	pagesN    int64
	tagsN     int64
	pageErr   error
	tagErr    error
	lastGrace atomic.Int64 // stored as UnixNano-scale seconds*1000
}

func (f *fakeOrphanDeleter) DeleteOrphanPages(_ context.Context, graceSeconds float64) (int64, error) {
	f.lastGrace.Store(int64(graceSeconds * 1000))
	f.pageCalls.Add(1)
	return f.pagesN, f.pageErr
}

func (f *fakeOrphanDeleter) DeleteOrphanTags(_ context.Context, graceSeconds float64) (int64, error) {
	f.lastGrace.Store(int64(graceSeconds * 1000))
	f.tagCalls.Add(1)
	return f.tagsN, f.tagErr
}

func TestRunOrphans_RunsImmediatelyOnIntervalAndNotifies(t *testing.T) {
	deleter := &fakeOrphanDeleter{pagesN: 2, tagsN: 3}
	var mu sync.Mutex
	counts := map[string]int64{}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		RunOrphans(ctx, deleter, 20*time.Millisecond, time.Hour, WithOnDeleted(func(target string, count int64) {
			mu.Lock()
			counts[target] += count
			mu.Unlock()
		}))
	}()

	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if deleter.pageCalls.Load() >= 2 && deleter.tagCalls.Load() >= 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("RunOrphans did not stop after ctx cancel")
	}

	if got := deleter.lastGrace.Load(); got != 3600*1000 {
		t.Fatalf("grace ms = %d, want %d", got, 3600*1000)
	}
	mu.Lock()
	defer mu.Unlock()
	if counts["orphan_pages"] < 4 || counts["orphan_tags"] < 6 {
		t.Fatalf("unexpected counts: %+v", counts)
	}
}

func TestRunOrphans_LogsErrorAndKeepsRunning(t *testing.T) {
	deleter := &fakeOrphanDeleter{
		pageErr: errors.New("pages boom"),
		tagErr:  errors.New("tags boom"),
		pagesN:  5,
		tagsN:   5,
	}
	var notified atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		RunOrphans(ctx, deleter, 20*time.Millisecond, time.Minute, WithOnDeleted(func(string, int64) {
			notified.Add(1)
		}))
	}()

	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if deleter.pageCalls.Load() >= 2 && deleter.tagCalls.Load() >= 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done

	if got := notified.Load(); got != 0 {
		t.Fatalf("onDeleted called %d times on errors, want 0", got)
	}
}
